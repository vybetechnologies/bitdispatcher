package cad

import (
	"testing"
	"time"
)

func citationFixture(t *testing.T) (*Engine, Actor, Citation, string) {
	t.Helper()
	e, _, path := testEngine(t)
	a := Actor{User: "officer", Role: "field"}
	p, _, err := e.SaveLASRecords(Actor{User: "admin", Role: "admin"}, []LASRecord{{Kind: "person", Source: "Synthetic fixture", Name: "Test Subject"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, authority := range []string{"las-property", "client-authorized", "government-delegation"} {
		if _, err := e.SaveCitationOffense(Actor{User: "admin", Role: "admin"}, CitationOffense{Code: "TEST", Description: "Fixture violation", Authority: authority, Active: true}); err != nil {
			t.Fatal(err)
		}
	}
	return e, a, Citation{PersonID: p[0].ID, Authority: "las-property", AuthorityRef: "Fixture property rule", Location: "Synthetic property", Occurred: time.Now().UTC().Format(time.RFC3339), Officer: "Test Officer", Violations: []CitationViolation{{Code: "TEST", Description: "Fixture violation"}}}, path
}
func TestCitationAuthorityFineAndImmutableIssue(t *testing.T) {
	e, a, c, _ := citationFixture(t)
	for _, authority := range []string{"las-property", "client-authorized", "government-delegation"} {
		c.Authority = authority
		saved, err := e.SaveCitation(a, c)
		if err != nil {
			t.Fatal(err)
		}
		if saved.Status != "draft" || saved.AmountCents != 0 || saved.AccessCode != "" {
			t.Fatal("bad draft")
		}
		issued, err := e.IssueCitation(a, saved.Number, saved.Version)
		if err != nil || len(issued.AccessCode) != 20 {
			t.Fatal("issue failed", err)
		}
		if _, err = e.SaveCitation(a, issued); err == nil {
			t.Fatal("edited issued citation")
		}
	}
	c.Authority = ""
	if _, err := e.SaveCitation(a, c); err == nil {
		t.Fatal("missing authority accepted")
	}
	c.Authority = "las-property"
	c.Violations[0].AmountCents = 100
	if _, err := e.SaveCitation(a, c); err == nil {
		t.Fatal("no-fine citation charged")
	}
	c.Fine = true
	c.Violations[0].AmountCents = -1
	if _, err := e.SaveCitation(a, c); err == nil {
		t.Fatal("negative fine accepted")
	}
}
func TestCitationPaymentReplayAndDeduplication(t *testing.T) {
	e, a, c, path := citationFixture(t)
	c.Fine = true
	c.Violations[0].AmountCents = 2500
	if _, err := e.SaveCitationOffense(Actor{User: "admin", Role: "admin"}, CitationOffense{Code: "TEST", Description: "Fixture violation", Authority: c.Authority, AmountCents: 2500, Active: true, Version: 1}); err != nil {
		t.Fatal(err)
	}
	saved, err := e.SaveCitation(a, c)
	if err != nil {
		t.Fatal(err)
	}
	issued, err := e.IssueCitation(a, saved.Number, saved.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.IssueCitation(Actor{User: "other", Role: "field"}, saved.Number, saved.Version); err == nil {
		t.Fatal("another officer issued draft")
	}
	checkout, err := e.SetCitationCheckout(issued.Number, "cs_fixture", "https://checkout.stripe.com/c/pay/test", time.Now().Add(time.Hour).Unix(), issued.Version)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SettleCitation(checkout.Number, "cs_fixture", "pi_fixture", "evt_fixture", 1, "usd"); err == nil {
		t.Fatal("wrong amount accepted")
	}
	if err = e.SettleCitation(checkout.Number, "wrong", "pi_fixture", "evt_fixture", 2500, "usd"); err == nil {
		t.Fatal("wrong session accepted")
	}
	if err = e.SettleCitation(checkout.Number, "cs_fixture", "pi_fixture", "evt_fixture", 2500, "usd"); err != nil {
		t.Fatal(err)
	}
	if err = e.SettleCitation(checkout.Number, "cs_fixture", "pi_fixture", "evt_duplicate", 2500, "usd"); err != nil {
		t.Fatal("duplicate receipt failed", err)
	}
	if _, err = e.VoidCitation(Actor{User: "admin", Role: "admin"}, checkout.Number, checkout.Version, "Fixture"); err == nil {
		t.Fatal("voided paid citation")
	}
	e.Close()
	restored, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	restored.Read(func(st *State) {
		if st.Citations[checkout.Number].Status != "paid" || st.Citations[checkout.Number].PaymentID != "pi_fixture" {
			t.Fatal("payment lost on restart")
		}
	})
}
