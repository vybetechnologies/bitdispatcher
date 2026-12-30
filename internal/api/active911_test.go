package api

import (
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"github.com/biodream-llc/bitdispatcher/internal/ng911"
	"github.com/biodream-llc/bitdispatcher/internal/paging"
	"strings"
	"testing"
	"time"
)

func TestLASActive911(t *testing.T) {
	now := time.Now()
	st := &cad.State{Units: map[string]*cad.Unit{"A": {Position: &cad.Position{At: now, Lat: 46, Lon: -96}}}, Incidents: map[string]*cad.Incident{"D": {Priority: 2, Location: &ng911.Location{Address: "100 TEST ST, Fargo"}}}}
	for _, x := range []struct {
		n    cad.Notice
		want string
	}{
		{cad.Notice{Type: cad.EvIncDispatch, Inc: "D", DispatchUnits: "A"}, "ADDR: 100 TEST ST"},
		{cad.Notice{Type: cad.EvEmergency, Unit: "A"}, "ADDR: 46,-96"},
		{cad.Notice{Type: cad.EvCivil, CivilAssignment: "CS-1", CivilUser: "private"}, "ID: CS-1"},
	} {
		p := activePage(st, x.n, now)
		body := paging.Active911Message(p)
		if !strings.Contains(body, x.want) || strings.Contains(body, "private") {
			t.Fatal(body)
		}
	}
	if activePage(st, cad.Notice{Type: cad.EvEmergency, Unit: "A"}, now.Add(time.Hour)).Lat != nil {
		t.Fatal("old GPS")
	}
	for _, kind := range []string{cad.EvEmergencyAck, cad.EvCivil, cad.EvCitation} {
		if activePage(st, cad.Notice{Type: kind}, now).Subject != "" {
			t.Fatal(kind)
		}
	}
}

func TestActive911Routes(t *testing.T) {
	r := readActiveRoutes("one=AB two=CD three=EF", "ZZ")
	users := []auth.Public{{Username: "one", MDTUnit: "U1"}, {Username: "two", MDTUnit: "U2"}, {Username: "three"}}
	st := &cad.State{Incidents: map[string]*cad.Incident{"D": {Units: []cad.Assignment{{Unit: "U1"}, {Unit: "U2"}}}}}
	st.Civil.Jobs = map[string]*cad.CivilJob{"J": {Assigned: "three", Status: "Assigned"}}
	n := cad.Notice{Type: cad.EvIncDispatch, Inc: "D", DispatchUnits: "U2"}
	if got := r.targets(n, users, st); len(got) != 1 || got["CD"] != "U2" {
		t.Fatal(got)
	}
	n.DispatchUnits = "U1, U2"
	if len(r.targets(n, users, st)) != 2 {
		t.Fatal("multiple units")
	}
	users[1].Disabled = true
	st.Incidents["D"].Units[0].Cleared = time.Now()
	if len(r.targets(n, users, st)) != 0 {
		t.Fatal("inactive unit")
	}
	n = cad.Notice{Type: cad.EvCivil, CivilAssignment: "J", CivilUser: "three"}
	got := r.targets(n, users, st)
	if _, ok := got["EF"]; !ok || len(got) != 1 {
		t.Fatal(got)
	}
	st.Civil.Jobs["J"].Assigned = "one"
	if len(r.targets(n, users, st)) != 0 {
		t.Fatal("stale assignment")
	}
	for _, n := range []cad.Notice{{Type: cad.EvCivilAlert, CivilUser: "private"}, {Type: cad.EvCivil, CivilIntake: "CS-2"}} {
		target := r.targets(n, users, st)
		if _, ok := target["ZZ"]; !ok || len(target) != 1 {
			t.Fatal("management only", target)
		}
		p := activePage(st, n, time.Now())
		if p.Subject == "" || strings.Contains(paging.Active911Message(p), "private") {
			t.Fatal("civil page")
		}
	}
	got = r.targets(cad.Notice{Type: cad.EvEmergency}, users, st)
	if _, ok := got["ZZ"]; !ok || len(got) != 1 {
		t.Fatal(got)
	}
	if len(readActiveRoutes("one=ZZ", "ZZ").people) != 0 {
		t.Fatal("shared group")
	}
}
