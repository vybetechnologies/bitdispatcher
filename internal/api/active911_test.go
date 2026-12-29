package api

import (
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
