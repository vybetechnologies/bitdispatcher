package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type citationTransport func(*http.Request) (*http.Response, error)

func (f citationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCitationCheckoutUsesLedgerAmountAndSignedSettlement(t *testing.T) {
	t.Run("settle", func(t *testing.T) { exerciseSquareCheckout(t, false) })
	t.Run("void", func(t *testing.T) { exerciseSquareCheckout(t, true) })
}
func exerciseSquareCheckout(t *testing.T, void bool) {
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
	config, _ := json.Marshal(citationSquareConfig{AccessToken: "fixtureAccessToken", SignatureKey: "fixtureSignature", MerchantID: "M1", LocationID: "LOC1"})
	if err := os.WriteFile(filepath.Join(s.DataDir, squareConfigFile), config, 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.citationHTTP = &http.Client{Transport: citationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://connect.squareup.com/v2/online-checkout/payment-links" || r.Header.Get("Authorization") != "Bearer fixtureAccessToken" {
			t.Error("unexpected provider")
		}
		var payload struct {
			Key   string `json:"idempotency_key"`
			Quick struct {
				Price    squareMoney `json:"price_money"`
				Name     string
				Location string `json:"location_id"`
			} `json:"quick_pay"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Key == "" || payload.Quick.Location != "LOC1" || payload.Quick.Price != (squareMoney{2500, "USD"}) || !strings.Contains(payload.Quick.Name, issued.Number) {
			t.Error("incorrect checkout")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"payment_link":{"id":"L1","order_id":"O1","url":"https://square.link/u/fixture"}}`))}, nil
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
	if void {
		supervisor := cad.Actor{User: "supervisor", Role: "supervisor"}
		version := s.citationCopy(issued.Number).Version
		reject := true
		s.citationHTTP = &http.Client{Transport: citationTransport(func(r *http.Request) (*http.Response, error) {
			body := `{"order":{"id":"O1","location_id":"LOC1","state":"DRAFT"}}`
			switch r.Method + " " + r.URL.Path {
			case "GET /v2/orders/O1":
			case "DELETE /v2/online-checkout/payment-links/L1":
				body = `{"cancelled_order_id":"O1"}`
				if reject {
					body = `{"cancelled_order_id":"other"}`
				}
			default:
				t.Error("unexpected request")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		if _, err := s.voidCitation(t.Context(), supervisor, issued.Number, version, "test"); err == nil {
			t.Fatal("voided without matching cancellation")
		}
		reject = false
		if v, err := s.voidCitation(t.Context(), supervisor, issued.Number, version, "test"); err != nil || v.Status != "void" {
			t.Fatal("void", err)
		}
		return
	}
	for _, amount := range []int{1, 2500, 2500} {
		event := map[string]any{"event_id": "event1", "type": "payment.updated", "merchant_id": "M1", "data": map[string]any{"object": map[string]any{"payment": map[string]any{"id": "payment1", "order_id": "O1", "location_id": "LOC1", "status": "COMPLETED", "amount_money": squareMoney{int64(amount), "USD"}}}}}
		raw, _ := json.Marshal(event)
		mac := hmac.New(sha256.New, []byte("fixtureSignature"))
		mac.Write([]byte(squareWebhookURL))
		mac.Write(raw)
		signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
		req, _ := http.NewRequest("POST", ts.URL+"/api/public/citations/square-webhook", strings.NewReader(string(raw)))
		req.Header.Set("x-square-hmacsha256-signature", signature)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if amount == 1 {
			if resp.StatusCode != 409 || s.citationCopy(issued.Number).Status != "issued" {
				t.Fatal("mismatch accepted")
			}
			continue
		}
		if resp.StatusCode != 204 {
			t.Fatal("signed receipt failed", resp.StatusCode)
		}
	}
	paid := s.citationCopy(issued.Number)
	if paid.Status != "paid" || paid.PaymentID != "payment1" {
		t.Fatal("payment not applied")
	}
}
