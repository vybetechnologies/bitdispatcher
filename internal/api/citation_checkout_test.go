package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type citationTransport func(*http.Request) (*http.Response, error)

func (f citationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCitationCheckoutUsesLedgerAmountAndSignedSettlement(t *testing.T) {
	t.Setenv("LAS_STRIPE_SECRET_KEY", "sk_test_fixture")
	t.Setenv("LAS_STRIPE_WEBHOOK_SECRET", "whsec_fixture")
	ts, s, _ := newServer(t)
	s.LAS = true
	s.citationRoutes()
	a := cad.Actor{User: "officer", Role: "field"}
	records, _, err := s.Eng.SaveLASRecords(cad.Actor{User: "admin", Role: "admin"}, []cad.LASRecord{{Kind: "person", Name: "Synthetic Payor", Source: "Fixture"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Eng.SaveCitationOffense(cad.Actor{User: "admin", Role: "admin"}, cad.CitationOffense{Code: "TEST", Description: "Test violation", Authority: "client-authorized", Active: true, AmountCents: 2500}); err != nil {
		t.Fatal(err)
	}
	draft, err := s.Eng.SaveCitation(a, cad.Citation{PersonID: records[0].ID, Authority: "client-authorized", AuthorityRef: "Synthetic client", Location: "Synthetic property", Occurred: time.Now().UTC().Format(time.RFC3339), Fine: true, Violations: []cad.CitationViolation{{Code: "TEST", Description: "Test violation", AmountCents: 2500}}})
	if err != nil {
		t.Fatal(err)
	}
	issued, err := s.Eng.IssueCitation(a, draft.Number, draft.Version)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.citationHTTP = &http.Client{Transport: citationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.stripe.com" {
			t.Fatal("unexpected provider")
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("line_items[0][price_data][unit_amount]") != "2500" || r.Form.Get("metadata[citation]") != issued.Number {
			t.Fatal("checkout trusted browser amount or omitted reference")
		}
		if r.Header.Get("Idempotency-Key") == "" {
			t.Fatal("checkout has no idempotency key")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"cs_fixture","url":"https://checkout.stripe.com/c/pay/fixture","status":"open","expires_at":9999999999}`)), Header: http.Header{}}, nil
	})}
	body, _ := json.Marshal(map[string]any{"number": issued.Number, "code": issued.AccessCode, "amountCents": 1})
	response, err := ts.Client().Post(ts.URL+"/api/public/citations/checkout", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != 200 || calls != 1 {
		t.Fatal(response.StatusCode, string(data))
	}
	if s.citationCopy(issued.Number).Status != "issued" {
		t.Fatal("redirect marked citation paid")
	}
	event := map[string]any{"id": "evt_fixture", "type": "checkout.session.completed", "livemode": false, "data": map[string]any{"object": map[string]any{"id": "cs_fixture", "payment_status": "paid", "amount_total": 2500, "currency": "usd", "payment_intent": "pi_fixture", "metadata": map[string]string{"citation": issued.Number}}}}
	raw, _ := json.Marshal(event)
	stamp := fmt.Sprint(time.Now().Unix())
	mac := hmac.New(sha256.New, []byte("whsec_fixture"))
	mac.Write([]byte(stamp + "."))
	mac.Write(raw)
	signature := "t=" + stamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
	for i := 0; i < 2; i++ {
		req, _ := http.NewRequest("POST", ts.URL+"/api/public/citations/stripe-webhook", strings.NewReader(string(raw)))
		req.Header.Set("Stripe-Signature", signature)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 204 {
			t.Fatal("signed receipt failed", resp.StatusCode)
		}
	}
	paid := s.citationCopy(issued.Number)
	if paid.Status != "paid" || paid.PaymentID != "pi_fixture" {
		t.Fatal("payment not applied")
	}
}
