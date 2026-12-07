package cad

import "testing"

func TestCitationCatalogEnforcesAdministratorCharges(t *testing.T) {
	e, a, c, _ := citationFixture(t)
	admin := Actor{User: "admin", Role: "admin"}
	o := CitationOffense{Code: "TEST", Description: "Fixture violation", Authority: c.Authority, Active: true, AmountCents: 2500, Version: 1}
	if _, err := e.SaveCitationOffense(a, o); err == nil {
		t.Fatal("officer changed catalog")
	}
	o, err := e.SaveCitationOffense(admin, o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.SaveCitation(a, c); err == nil {
		t.Fatal("officer waived fixed fine")
	}
	c.Fine = true
	c.Violations[0].AmountCents = 2500
	c.Violations[0].Code = "INVENTED"
	if _, err = e.SaveCitation(a, c); err == nil {
		t.Fatal("invented offense accepted")
	}
	c.Violations[0].Code = "TEST"
	c.Violations[0].AmountCents = 100
	if _, err = e.SaveCitation(a, c); err == nil {
		t.Fatal("officer changed fixed fine")
	}
	c.Violations[0].AmountCents = 2500
	draft, err := e.SaveCitation(a, c)
	if err != nil {
		t.Fatal(err)
	}
	issued, err := e.IssueCitation(a, draft.Number, draft.Version)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := e.SaveCitation(a, c)
	if err != nil {
		t.Fatal(err)
	}
	o.Active = false
	if _, err = e.SaveCitationOffense(admin, o); err != nil {
		t.Fatal(err)
	}
	if _, err = e.IssueCitation(a, pending.Number, pending.Version); err == nil {
		t.Fatal("disabled offense issued from stale draft")
	}
	e.Read(func(st *State) {
		if st.Citations[issued.Number].AmountCents != 2500 {
			t.Fatal("catalog change altered issued citation")
		}
	})
}
