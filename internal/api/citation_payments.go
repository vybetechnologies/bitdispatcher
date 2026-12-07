package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type citationRate struct {
	At time.Time
	N  int
}

func (s *Server) citationPaymentsReady() bool {
	cfg := s.citationStripeConfig()
	k := cfg.SecretKey
	return !s.isTraining && citationStripeKey(k) && strings.HasPrefix(s.citationStripeConfig().WebhookSecret, "whsec_")
}
func (s *Server) citationPublicAllowed(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	origin := r.Header.Get("Origin")
	if origin != "" && origin != citationPortal && origin != "https://cad.lakesareasecurity.com" {
		fail(w, 403, "use the LAS citation portal")
		return false
	}
	if s.isTraining {
		fail(w, 403, "public access is disabled in training")
		return false
	}
	s.citationMu.Lock()
	defer s.citationMu.Unlock()
	if s.citationRates == nil {
		s.citationRates = map[string]citationRate{}
	}
	now := time.Now()
	key := clientIP(r)
	for k, v := range s.citationRates {
		if now.Sub(v.At) > time.Minute {
			delete(s.citationRates, k)
		}
	}
	v := s.citationRates[key]
	if v.At.IsZero() {
		v.At = now
	}
	if v.N >= 60 || len(s.citationRates) >= 2048 {
		w.Header().Set("Retry-After", "60")
		fail(w, 429, "too many requests; try again in a minute")
		return false
	}
	v.N++
	s.citationRates[key] = v
	return true
}

type stripeCitationSession struct {
	ID            string            `json:"id"`
	URL           string            `json:"url"`
	Expires       int64             `json:"expires_at"`
	Status        string            `json:"status"`
	PaymentStatus string            `json:"payment_status"`
	Amount        int64             `json:"amount_total"`
	Currency      string            `json:"currency"`
	PaymentIntent string            `json:"payment_intent"`
	Metadata      map[string]string `json:"metadata"`
}

func (s *Server) stripeCitationRequest(ctx context.Context, method, path string, form url.Values, key string) (stripeCitationSession, error) {
	var out stripeCitationSession
	req, err := http.NewRequestWithContext(ctx, method, "https://api.stripe.com/v1/checkout/sessions"+path, strings.NewReader(form.Encode()))
	if err != nil {
		return out, err
	}
	req.SetBasicAuth(s.citationStripeConfig().SecretKey, "")
	req.Header.Set("Stripe-Version", "2026-11-18.endive")
	if method == "POST" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	client := s.citationHTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	response, err := client.Do(req)
	if err != nil {
		return out, fmt.Errorf("payment provider is unavailable; retry later")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return out, fmt.Errorf("payment provider could not create checkout; contact LAS")
	}
	err = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&out)
	return out, err
}
func (s *Server) citationPaymentRoutes() {
	s.mux.HandleFunc("POST /api/public/citations/checkout", func(w http.ResponseWriter, r *http.Request) {
		if !s.citationPublicAllowed(w, r) {
			return
		}
		if !s.citationPaymentsReady() {
			fail(w, 503, "Online payments will be available after LAS connects its Stripe account. No payment has been taken.")
			return
		}
		c := s.lookupPublicCitation(w, r)
		if c == nil {
			return
		}
		s.citationMu.Lock()
		defer s.citationMu.Unlock()
		c = s.citationCopy(c.Number)
		if c == nil || c.Status != "issued" || !c.Fine || c.PaymentID != "" {
			fail(w, 409, "this citation does not have an unpaid fine")
			return
		}
		if c.CheckoutID != "" {
			old, err := s.stripeCitationRequest(r.Context(), "GET", "/"+url.PathEscape(c.CheckoutID), nil, "")
			if err != nil {
				fail(w, 502, err.Error())
				return
			}
			if old.PaymentStatus == "paid" {
				if err := s.Eng.SettleCitation(c.Number, old.ID, old.PaymentIntent, "reconcile:"+old.ID, old.Amount, old.Currency); err != nil {
					fail(w, 409, "payment is being reconciled; contact LAS")
					return
				}
				fail(w, 409, "this citation has already been paid")
				return
			}
			if old.Status == "open" && old.URL != "" {
				if !validStripeCheckout(old.URL) {
					fail(w, 502, "invalid checkout response")
					return
				}
				writeJSON(w, 200, map[string]string{"url": old.URL})
				return
			}
			if old.Status != "expired" {
				fail(w, 409, "checkout is being processed; retry shortly")
				return
			}
		}
		form := url.Values{"mode": {"payment"}, "payment_method_types[0]": {"card"}, "success_url": {citationPortal + "/#/citations?payment=returned"}, "cancel_url": {citationPortal + "/#/citations?payment=cancelled"}, "client_reference_id": {c.Number}, "metadata[citation]": {c.Number}, "metadata[version]": {strconv.Itoa(c.Version)}, "line_items[0][price_data][currency]": {"usd"}, "line_items[0][price_data][unit_amount]": {strconv.FormatInt(c.AmountCents, 10)}, "line_items[0][price_data][product_data][name]": {"Lakes Area Security citation " + c.Number}, "line_items[0][quantity]": {"1"}}
		session, err := s.stripeCitationRequest(r.Context(), "POST", "", form, fmt.Sprintf("las-citation-%s-%d", c.Number, c.Version))
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		if session.ID == "" || !validStripeCheckout(session.URL) {
			fail(w, 502, "invalid checkout response")
			return
		}
		if _, err = s.Eng.SetCitationCheckout(c.Number, session.ID, session.URL, session.Expires, c.Version); err != nil {
			fail(w, 409, "citation changed; look it up again before paying")
			return
		}
		writeJSON(w, 200, map[string]string{"url": session.URL})
	})
	s.mux.HandleFunc("POST /api/public/citations/stripe-webhook", func(w http.ResponseWriter, r *http.Request) {
		if !s.citationPaymentsReady() {
			fail(w, 503, "payments are not connected")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil || !verifyCitationStripe(body, r.Header.Get("Stripe-Signature"), s.citationStripeConfig().WebhookSecret, time.Now()) {
			fail(w, 400, "invalid webhook signature")
			return
		}
		var event struct {
			ID   string `json:"id"`
			Type string `json:"type"`
			Live bool   `json:"livemode"`
			Data struct {
				Object stripeCitationSession `json:"object"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &event) != nil || event.ID == "" {
			fail(w, 400, "invalid event")
			return
		}
		if event.Live != citationStripeLive(s.citationStripeConfig().SecretKey) {
			fail(w, 400, "payment mode mismatch")
			return
		}
		if event.Type != "checkout.session.completed" && event.Type != "checkout.session.async_payment_succeeded" {
			w.WriteHeader(204)
			return
		}
		session := event.Data.Object
		if session.Metadata["citation"] == "" {
			w.WriteHeader(204)
			return
		}
		if session.PaymentStatus != "paid" {
			w.WriteHeader(204)
			return
		}
		s.citationMu.Lock()
		defer s.citationMu.Unlock()
		if err := s.Eng.SettleCitation(session.Metadata["citation"], session.ID, session.PaymentIntent, event.ID, session.Amount, session.Currency); err != nil {
			fail(w, 409, "payment could not be matched; retry or reconcile with LAS")
			return
		}
		w.WriteHeader(204)
	})
}
func validStripeCheckout(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "checkout.stripe.com" && u.User == nil
}
func verifyCitationStripe(body []byte, header, secret string, now time.Time) bool {
	timestamp := ""
	signatures := []string{}
	for _, v := range strings.Split(header, ",") {
		k, value, ok := strings.Cut(v, "=")
		if !ok {
			continue
		}
		if k == "t" {
			timestamp = value
		}
		if k == "v1" {
			signatures = append(signatures, value)
		}
	}
	n, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || now.Unix()-n > 300 || n-now.Unix() > 300 {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	expected := mac.Sum(nil)
	for _, s := range signatures {
		b, err := hex.DecodeString(s)
		if err == nil && hmac.Equal(expected, b) {
			return true
		}
	}
	return false
}
