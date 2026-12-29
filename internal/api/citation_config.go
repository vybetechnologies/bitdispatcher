package api

import (
	"encoding/json"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const squareConfigFile = "citation-square.json"
const squareWebhookURL = "https://cad.lakesareasecurity.com/api/public/citations/square-webhook"

type citationSquareConfig struct {
	AccessToken  string `json:"accessToken"`
	SignatureKey string `json:"signatureKey"`
	LocationID   string `json:"locationId"`
	MerchantID   string `json:"merchantId"`
}

func (s *Server) citationSquareConfig() citationSquareConfig {
	var c citationSquareConfig
	if s.DataDir != "" {
		if b, err := os.ReadFile(filepath.Join(s.DataDir, squareConfigFile)); err == nil {
			if json.Unmarshal(b, &c) != nil {
				return citationSquareConfig{}
			}
		}
	}
	return c
}
func (s *Server) citationPaymentsReady() bool {
	c := s.citationSquareConfig()
	return !s.isTraining && c.AccessToken != "" && c.LocationID != "" && c.SignatureKey != "" && c.MerchantID != ""
}
func (s *Server) citationConfigurationRoutes() {
	s.handle("PUT /api/admin/citation-payments", auth.Admin, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		if s.isTraining || s.DataDir == "" {
			fail(w, 409, "configure payments from the live admin console")
			return
		}
		var c citationSquareConfig
		if !readJSON(w, r, &c) {
			return
		}
		c.AccessToken = strings.TrimSpace(c.AccessToken)
		c.SignatureKey = strings.TrimSpace(c.SignatureKey)
		c.LocationID = strings.TrimSpace(c.LocationID)
		if len(c.AccessToken) < 12 || len(c.AccessToken) > 1024 || len(c.SignatureKey) < 12 || len(c.SignatureKey) > 256 || c.LocationID == "" || len(c.LocationID) > 64 || strings.ContainsAny(c.AccessToken+c.SignatureKey+c.LocationID, " \r\n\t") || !squareID(c.LocationID) {
			fail(w, 422, "provide a Square production access token, location ID and webhook signature key")
			return
		}
		s.citationMu.Lock()
		defer s.citationMu.Unlock()
		var response struct {
			Location struct {
				ID, Status, Currency string
				MerchantID           string `json:"merchant_id"`
				Capabilities         []string
			}
		}
		if s.squareRequest(r.Context(), c, "GET", "/locations/"+url.PathEscape(c.LocationID), nil, &response) != nil || response.Location.ID != c.LocationID || response.Location.Status != "ACTIVE" || response.Location.Currency != "USD" || response.Location.MerchantID == "" {
			fail(w, 422, "verify the Square production token and active USD location")
			return
		}
		c.MerchantID = response.Location.MerchantID
		old := s.citationSquareConfig()
		if old.MerchantID != "" && (old.MerchantID != c.MerchantID || old.LocationID != c.LocationID) {
			open := false
			s.Eng.Read(func(st *cad.State) {
				for _, v := range st.Citations {
					if v.Status == "issued" && v.CheckoutID != "" {
						open = true
						break
					}
				}
			})
			if open {
				fail(w, 409, "settle existing payment links before changing Square locations")
				return
			}
		}
		b, _ := json.Marshal(c)
		path := filepath.Join(s.DataDir, squareConfigFile)
		if os.WriteFile(path+".tmp", b, 0600) != nil || os.Rename(path+".tmp", path) != nil {
			fail(w, 500, "could not save payment configuration")
			return
		}
		s.Eng.Record(a, cad.EvIntegration, map[string]any{"kind": "citation-square", "configured": true})
		writeJSON(w, 200, map[string]bool{"connected": true})
	})
}
