package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type citationRate struct {
	At time.Time
	N  int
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

const squareLinks = "/online-checkout/payment-links"

var squareID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,192}$`).MatchString

type squareMoney struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}
type squarePayment struct {
	ID, Status string
	Location   string      `json:"location_id"`
	Order      string      `json:"order_id"`
	Money      squareMoney `json:"amount_money"`
}

func (s *Server) squareRequest(ctx context.Context, c citationSquareConfig, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://connect.squareup.com/v2"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	req.Header.Set("Square-Version", "2026-12-16")
	req.Header.Set("Content-Type", "application/json")
	client := s.citationHTTP
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Square is unavailable. Try again later")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out) != nil {
		return fmt.Errorf("Square could not confirm checkout. Contact LAS")
	}
	return nil
}

func validSquareCheckout(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "square.link" && u.User == nil && strings.HasPrefix(u.Path, "/u/") && len(u.Path) > 3
}
func squareIDs(value string) (string, string, bool) {
	parts := strings.Split(value, ":")
	if len(parts) != 3 || parts[0] != "square" || !squareID(parts[1]) || !squareID(parts[2]) {
		return "", "", false
	}
	return parts[1], parts[2], true
}
func (s *Server) settleSquare(c *cad.Citation, cfg citationSquareConfig, p squarePayment, event string) error {
	_, order, ok := squareIDs(c.CheckoutID)
	if !ok || order != p.Order || p.Status != "COMPLETED" || p.Location != cfg.LocationID || p.Money.Currency != "USD" || p.Money.Amount != c.AmountCents || !squareID(p.ID) {
		return fmt.Errorf("payment mismatch")
	}
	return s.Eng.SettleCitation(c.Number, c.CheckoutID, p.ID, event, p.Money.Amount, "usd")
}

// A closed order cannot be reused or voided. Reconcile a missed notification
// using Square's payment record before returning a checkout link again.
func (s *Server) squareOrder(ctx context.Context, cfg citationSquareConfig, c *cad.Citation) (string, error) {
	_, id, ok := squareIDs(c.CheckoutID)
	if !ok {
		return "", fmt.Errorf("a previous checkout needs LAS review")
	}
	var resp struct {
		Order struct {
			ID, State string
			Location  string `json:"location_id"`
			Tenders   []struct{ ID string }
		}
	}
	if err := s.squareRequest(ctx, cfg, "GET", "/orders/"+id, nil, &resp); err != nil {
		return "", err
	}
	o := resp.Order
	if o.ID != id || o.Location != cfg.LocationID {
		return "", fmt.Errorf("order mismatch")
	}
	if o.State == "COMPLETED" && len(o.Tenders) == 1 && squareID(o.Tenders[0].ID) {
		var result struct{ Payment squarePayment }
		pid := o.Tenders[0].ID
		if s.squareRequest(ctx, cfg, "GET", "/payments/"+pid, nil, &result) == nil && result.Payment.ID == pid && s.settleSquare(c, cfg, result.Payment, "reconcile:"+pid) == nil {
			return "", fmt.Errorf("this citation has already been paid")
		}
	}
	if len(o.Tenders) != 0 || o.State != "OPEN" && o.State != "DRAFT" && o.State != "CANCELED" {
		return "", fmt.Errorf("payment is being reconciled. Contact LAS")
	}
	return o.State, nil
}
func (s *Server) citationPaymentRoutes() {
	s.mux.HandleFunc("POST /api/public/citations/checkout", func(w http.ResponseWriter, r *http.Request) {
		if !s.citationPublicAllowed(w, r) {
			return
		}
		if !s.citationPaymentsReady() {
			fail(w, 503, "Square payments are not connected. No payment has been taken.")
			return
		}
		c := s.lookupPublicCitation(w, r)
		if c == nil {
			return
		}
		s.citationMu.Lock()
		defer s.citationMu.Unlock()
		cfg := s.citationSquareConfig()
		c = s.citationCopy(c.Number)
		if c == nil || c.Status != "issued" || !c.Fine || c.PaymentID != "" || c.AmountCents <= 0 {
			fail(w, 409, "this citation does not have an unpaid fine")
			return
		}
		if c.CheckoutID != "" {
			state, err := s.squareOrder(r.Context(), cfg, c)
			if err != nil {
				fail(w, 409, err.Error())
				return
			}
			if state != "CANCELED" {
				if !validSquareCheckout(c.CheckoutURL) {
					fail(w, 409, "invalid existing checkout")
					return
				}
				writeJSON(w, 200, map[string]string{"url": c.CheckoutURL})
				return
			}
		}
		key := sha256.Sum256([]byte(fmt.Sprintf("las-citation-%s-%s-%d", cfg.LocationID, c.Number, c.Version)))
		in := map[string]any{
			"idempotency_key":  fmt.Sprintf("%x", key[:20]),
			"quick_pay":        map[string]any{"name": "Lakes Area Security citation " + c.Number, "price_money": squareMoney{c.AmountCents, "USD"}, "location_id": cfg.LocationID},
			"checkout_options": map[string]any{"redirect_url": citationPortal + "/#/citations?payment=returned", "allow_tipping": false},
		}
		var resp struct {
			Link struct {
				ID, URL string
				Order   string `json:"order_id"`
			} `json:"payment_link"`
		}
		if err := s.squareRequest(r.Context(), cfg, "POST", squareLinks, in, &resp); err != nil {
			fail(w, 502, err.Error())
			return
		}
		link := resp.Link
		if !squareID(link.ID) || !squareID(link.Order) || !validSquareCheckout(link.URL) {
			fail(w, 502, "invalid Square payment link")
			return
		}
		if _, err := s.Eng.SetCitationCheckout(c.Number, "square:"+link.ID+":"+link.Order, link.URL, 0, c.Version); err != nil {
			fail(w, 409, "citation changed. Look it up again before paying")
			return
		}
		writeJSON(w, 200, map[string]string{"url": link.URL})
	})
	s.mux.HandleFunc("POST /api/public/citations/square-webhook", s.squareWebhook)
}

func verifySquare(body []byte, signature, key string) bool {
	got, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || key == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(squareWebhookURL))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}
func (s *Server) squareWebhook(w http.ResponseWriter, r *http.Request) {
	if !s.citationPaymentsReady() {
		fail(w, 503, "payments are not connected")
		return
	}
	cfg := s.citationSquareConfig()
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !verifySquare(data, r.Header.Get("x-square-hmacsha256-signature"), cfg.SignatureKey) {
		fail(w, 400, "invalid webhook signature")
		return
	}
	var event struct {
		ID       string `json:"event_id"`
		Merchant string `json:"merchant_id"`
		Type     string
		Data     struct {
			Object struct{ Payment squarePayment }
		}
	}
	if json.Unmarshal(data, &event) != nil || event.ID == "" {
		fail(w, 400, "invalid event")
		return
	}
	p := event.Data.Object.Payment
	if event.Type != "payment.created" && event.Type != "payment.updated" || event.Merchant != cfg.MerchantID || p.Status != "COMPLETED" || p.Location != cfg.LocationID || p.Order == "" {
		w.WriteHeader(204)
		return
	}
	s.citationMu.Lock()
	defer s.citationMu.Unlock()
	var match cad.Citation
	s.Eng.Read(func(st *cad.State) {
		for _, c := range st.Citations {
			if _, order, ok := squareIDs(c.CheckoutID); ok && order == p.Order {
				match = *c
				break
			}
		}
	})
	if match.Number == "" && s.intake.settle(s, p) != nil {
		fail(w, 503, "retry settlement")
		return
	}
	if match.Number != "" && s.settleSquare(&match, cfg, p, event.ID) != nil {
		fail(w, 409, "payment could not be matched")
		return
	}
	w.WriteHeader(204)
}
