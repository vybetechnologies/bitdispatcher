package api

import (
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"testing"
)

func TestCitationOffenseAdministrationRequiresAdmin(t *testing.T) {
	ts, s, pw := newServer(t)
	s.LAS = true
	s.citationRoutes()
	officer := login(t, ts, "d1", pw["d1"])
	admin := login(t, ts, "admin", pw["admin"])
	offense := cad.CitationOffense{Code: "FIXTURE", Description: "Synthetic rule", Authority: "las-property", Active: true, AmountCents: 2500}
	if code, _ := officer.do("PUT", "/api/admin/citation-offenses", offense, true); code != 403 {
		t.Fatalf("non-admin catalog write returned %d", code)
	}
	if code, b := admin.do("PUT", "/api/admin/citation-offenses", offense, true); code != 200 {
		t.Fatalf("admin save %d %s", code, b)
	}
	if code, _ := officer.do("GET", "/api/citations/offenses", nil, true); code != 200 {
		t.Fatalf("officer cannot select catalog: %d", code)
	}
}
