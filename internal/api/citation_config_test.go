package api

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCitationConfigurationNeverReturnsSecrets(t *testing.T) {
	ts, s, pw := newServer(t)
	s.LAS = true
	s.citationRoutes()
	admin := login(t, ts, "admin", pw["admin"])
	s.citationHTTP = &http.Client{Transport: citationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://connect.squareup.com/v2/locations/LOC1" || r.Header.Get("Authorization") != "Bearer fixtureAccessToken" {
			t.Error("unexpected auth or location")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"location":{"id":"LOC1","merchant_id":"M1","currency":"USD","status":"ACTIVE"}}`))}, nil
	})}
	code, body := admin.do("PUT", "/api/admin/citation-payments", map[string]string{"accessToken": "fixtureAccessToken", "signatureKey": "fixtureSignature", "locationId": "LOC1"}, true)
	if code != 200 {
		t.Fatal(code, string(body))
	}
	code, body = admin.do("GET", "/api/citations/meta", nil, true)
	if code != 200 || !strings.Contains(string(body), `"paymentsReady":true`) || strings.Contains(string(body), "fixtureAccessToken") || strings.Contains(string(body), "fixtureSignature") {
		t.Fatal("payment metadata leaked credentials or did not update", code, string(body))
	}
	info, err := os.Stat(filepath.Join(s.DataDir, squareConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Fatal("configuration not persisted")
	}
}
