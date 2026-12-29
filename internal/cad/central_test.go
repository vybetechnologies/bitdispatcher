package cad

import (
	"github.com/biodream-llc/bitdispatcher/internal/ng911"
	"testing"
)

func TestCentral(t *testing.T) {
	e, err := OpenWithDefaults(t.TempDir()+"/ledger.jsonl", LASSettings(), LASCallTypes())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	id := "12-A-1901"
	if err = e.SaveUnit(SystemActor, UnitDef{ID: id, Type: "patrol"}); err != nil {
		t.Fatal(err)
	}
	say := func(k, c string) {
		t.Helper()
		if _, err := e.CentralRadio(k, id, c, "Test location"); err != nil {
			t.Fatal(k, c, err)
		}
	}
	say("a", "10-08")
	say("b", "10-92")
	say("b", "10-92")
	u := e.st.Units[id]
	if len(e.st.Incidents) != 1 || u.Status != Available {
		t.Fatal("patrol hit")
	}
	say("c", "10-91")
	num := u.Incident
	say("d", "10-88")
	say("e", "10-98")
	if num == "" || u.Incident != num || len(e.st.Incidents) != 2 {
		t.Fatal("detail split")
	}
	say("f", "10-08")
	if e.st.Incidents[num].Status != Closed || u.Status != Available {
		t.Fatal("detail not closed")
	}
	lat, lon := 46.85, -96.8
	n := NewIncident{Type: "PATROL", Priority: 4, LocVerified: true, Location: &ng911.Location{Address: "Fixture", Lat: &lat, Lon: &lon}}
	number, unit, err := e.CentralIntake("test", n, map[string]bool{id: true}, false)
	if err != nil || unit != id {
		t.Fatal("dispatch", number, unit, err)
	}
	if again, _, _ := e.CentralIntake("test", n, nil, false); again != number {
		t.Fatal("duplicate")
	}
	say("g", "10-04")
	say("h", "10-77")
	say("i", "10-97")
	say("j", "10-98")
	say("k", "10-99")
	say("site", "10-91")
	call := u.Incident
	rev := e.st.Incidents[call].Updated
	if err = e.CentralUpdate("stale", id, call, "close", "", rev.Add(-1)); err == nil {
		t.Fatal("stale update accepted")
	}
	if err = e.CentralUpdate("done", id, call, "close", "", rev); err != nil {
		t.Fatal(err)
	}
	if e.st.Incidents[call].Status != Closed || u.Status != Available {
		t.Fatal("routine close")
	}
	n.Location = &ng911.Location{Address: "100 Test St, Fargo, ND 58103"}
	n.LocVerified = false
	if _, assigned, err := e.CentralIntake("street", n, map[string]bool{id: true}, true); err != nil || assigned != id {
		t.Fatal("unplotted dispatch", assigned, err)
	}
	say("l", "10-31")
	if len(e.st.Emergencies) != 1 {
		t.Fatal("no alarm")
	}
}
