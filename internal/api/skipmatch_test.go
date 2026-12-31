package api

import (
	"context"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestSkipmatchCreateAndReuse(t *testing.T) {
	ts, s, pw := newServer(t)
	s.LAS = true
	t.Setenv("LAS_SKIPMATCH_KEY", "test")
	actor := cad.Actor{User: "officer", Role: "field"}
	calls := 0
	s.skipTransport = enformionTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host == "skipmatch.com" && r.Header.Get("Authorization") != "Bearer test" {
			t.Fatal("authentication")
		}
		var body string
		switch r.URL.Path {
		case "/api/v1/credit":
			body = `{"available_cents":100,"single_search_cents":10}`
		case "/api/v1/searches":
			b, _ := io.ReadAll(r.Body)
			if strings.Contains(string(b), "1982") || !strings.Contains(string(b), `"max_charge_cents":10`) || r.Header.Get("Idempotency-Key") == "" {
				t.Fatal("bad search")
			}
			body = `{"order_id":"fake","status":"queued"}`
		case "/api/v1/orders/fake":
			body = `{"order_id":"fake","status":"delivered","row_count":1,"hit_count":1}`
		case "/api/v1/orders/fake/download":
			body = `{"url":"https://test.s3.amazonaws.com/file"}`
		case "/file":
			if r.Header.Get("Authorization") != "" {
				t.Fatal("key on download")
			}
			body = "FirstName,LastName,Phone1,Phone1Type,Email1\nAlex,Sample,2025550123,Mobile,alex@example.org\n"
		default:
			t.Fatal("bad endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	address := lookupAddress{"100 Example St", "Fargo", "ND", "58102"}
	search := func(addr lookupAddress, allow bool) []cad.LASRecord {
		rows, msg := s.skipFallback(context.Background(), actor, "Alex Sample", "1982-02-03", "LAS", addr, func(*cad.State) bool { return allow })
		if strings.Contains(msg, "Skipmatch") {
			t.Fatal("provider disclosed")
		}
		return rows
	}
	search(lookupAddress{}, true)
	search(address, false)
	if calls != 0 {
		t.Fatal("ineligible search")
	}
	s.mdtLookupRoutes()
	s.Eng.SaveUnit(cad.SystemActor, cad.UnitDef{ID: "SEC1", Type: "patrol", Agency: "LAS"})
	s.Auth.SetMDTUnit("admin", "SEC1")
	admin := login(t, ts, "admin", pw["admin"])
	q := map[string]any{"kind": "person", "name": "Alex Sample", "purpose": "patrol", "street": address.Street, "city": address.City, "region": address.Region, "zip": address.ZIP}
	for i := 0; i < 2; i++ {
		code, body := admin.do("POST", "/api/mdt/records/search", q, true)
		if code != 200 || !strings.Contains(string(body), "2025550123") || strings.Contains(strings.ToLower(string(body)), "skipmatch") || calls != 5 {
			t.Fatalf("MDT search %d status %d calls %d %s", i, code, calls, body)
		}
		q["street"] = "Another address"
	}
	rows := search(address, true)
	if len(rows) != 1 || len(rows[0].Person.Phones) != 1 || rows[0].DOB != "" || rows[0].ID == "" || lasLookupSource(rows[0]) != "LAS directory" {
		t.Fatal("import", len(rows), calls)
	}
	again := search(address, true)
	if len(again) != 1 || again[0].ID != rows[0].ID || calls != 5 {
		t.Fatal("did not reuse")
	}
}
func TestSkipmatchBudget(t *testing.T) {
	for _, credit := range []string{`{"available_cents":0,"single_search_cents":10}`, `{"available_cents":100,"single_search_cents":11}`} {
		c := skipClient{&http.Client{Transport: enformionTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.URL.Path != "/api/v1/credit" {
				t.Fatal("unexpected order")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(credit))}, nil
		})}, "test"}
		if _, err := c.search(context.Background(), skipOwner{}, "test"); err == nil {
			t.Fatal("should not order")
		}
	}
}
