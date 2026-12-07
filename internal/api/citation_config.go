package api

import (
	"encoding/json"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type citationStripeConfig struct {
	SecretKey     string `json:"secretKey"`
	WebhookSecret string `json:"webhookSecret"`
}

func (s *Server) citationStripeConfig() citationStripeConfig {
	var c citationStripeConfig
	if s.DataDir != "" {
		if b, err := os.ReadFile(filepath.Join(s.DataDir, "citation-payments.json")); err == nil {
			_ = json.Unmarshal(b, &c)
		}
	}
	if v := os.Getenv("LAS_STRIPE_SECRET_KEY"); v != "" {
		c.SecretKey = v
	}
	if v := os.Getenv("LAS_STRIPE_WEBHOOK_SECRET"); v != "" {
		c.WebhookSecret = v
	}
	return c
}
func (s *Server) citationConfigurationRoutes() {
	s.handle("PUT /api/admin/citation-payments", auth.Admin, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		if s.isTraining {
			fail(w, 409, "connect the account from the live admin console")
			return
		}
		if os.Getenv("LAS_STRIPE_SECRET_KEY") != "" || os.Getenv("LAS_STRIPE_WEBHOOK_SECRET") != "" {
			fail(w, 409, "these credentials are managed by the server environment")
			return
		}
		var in citationStripeConfig
		if !readJSON(w, r, &in) {
			return
		}
		s.citationMu.Lock()
		defer s.citationMu.Unlock()
		c := s.citationStripeConfig()
		if in.SecretKey != "" {
			c.SecretKey = strings.TrimSpace(in.SecretKey)
		}
		if in.WebhookSecret != "" {
			c.WebhookSecret = strings.TrimSpace(in.WebhookSecret)
		}
		if !citationStripeKey(c.SecretKey) || !strings.HasPrefix(c.WebhookSecret, "whsec_") || len(c.SecretKey) > 256 || len(c.WebhookSecret) > 256 || strings.ContainsAny(c.SecretKey+c.WebhookSecret, "\r\n") {
			fail(w, 422, "enter the Stripe secret key and webhook signing secret")
			return
		}
		if s.DataDir == "" {
			fail(w, 503, "persistent configuration storage is unavailable")
			return
		}
		b, _ := json.Marshal(c)
		path := filepath.Join(s.DataDir, "citation-payments.json")
		if err := os.WriteFile(path+".tmp", b, 0600); err != nil {
			fail(w, 500, "could not save payment configuration")
			return
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			fail(w, 500, "could not save payment configuration")
			return
		}
		s.Eng.Record(a, cad.EvIntegration, map[string]any{"kind": "citation-stripe", "configured": true, "live": citationStripeLive(c.SecretKey)})
		writeJSON(w, 200, map[string]bool{"connected": true})
	})
}

func citationStripeKey(k string) bool {
	return strings.HasPrefix(k, "sk_live_") || strings.HasPrefix(k, "sk_test_") || strings.HasPrefix(k, "rk_live_") || strings.HasPrefix(k, "rk_test_")
}
func citationStripeLive(k string) bool {
	return strings.HasPrefix(k, "sk_live_") || strings.HasPrefix(k, "rk_live_")
}
