package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCitationConfigurationNeverReturnsSecrets(t *testing.T) {
	t.Setenv("LAS_STRIPE_SECRET_KEY", "")
	t.Setenv("LAS_STRIPE_WEBHOOK_SECRET", "")
	ts, s, pw := newServer(t)
	s.LAS = true
	s.citationRoutes()
	admin := login(t, ts, "admin", pw["admin"])
	code, body := admin.do("PUT", "/api/admin/citation-payments", map[string]string{"secretKey": "rk_test_synthetic_only", "webhookSecret": "whsec_synthetic_only"}, true)
	if code != 200 {
		t.Fatal(code, string(body))
	}
	code, body = admin.do("GET", "/api/citations/meta", nil, true)
	if code != 200 || !strings.Contains(string(body), `"paymentsReady":true`) || strings.Contains(string(body), "rk_test_") || strings.Contains(string(body), "whsec_") {
		t.Fatal("payment metadata leaked credentials or did not update", code, string(body))
	}
	info, err := os.Stat(filepath.Join(s.DataDir, "citation-payments.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Fatal("configuration not persisted")
	}
}
