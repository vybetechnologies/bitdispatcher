package cad

import (
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/ng911"
	"sort"
	"time"
)

const MissedChecks = "Central - three unanswered status checks"

// Serialize the last response check and the emergency with other CAD writes.
func (e *Engine) CentralMissedChecks(key, id string, checked, status time.Time) (string, int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	u := e.st.Units[id]
	if u == nil || u.Emergency != "" || u.Status == OutOfService || !u.Checked.Equal(checked) || !u.StatusAt.Equal(status) || e.st.Emergencies[key] != nil {
		return "", 0, nil
	}
	now := e.now()
	a := centralActor(key)
	em := Emergency{Key: key, Unit: id, Alias: id, ChannelName: MissedChecks, Raised: now}
	if _, err := e.write(a, EvEmergency, refs{Unit: id, Incident: u.Incident}, em); err != nil {
		return "", 0, err
	}
	n := NewIncident{Type: "EMERG", Priority: 1, Agency: u.Agency, Narrative: "Officer emergency. " + id + " missed three status checks. Verify location in CAD."}
	if e.st.CallTypes[n.Type] == nil {
		n.Type = "OTHER"
	}
	if p := u.Position; p != nil && !p.At.After(now) && now.Sub(p.At) <= 2*time.Minute {
		lat, lon := p.Lat, p.Lon
		n.Location = &ng911.Location{Lat: &lat, Lon: &lon, Address: "Last reported GPS for " + id + " at " + p.At.UTC().Format(time.RFC3339)}
	}
	number, err := e.createIncidentLocked(centralActor(key+"-call"), n)
	if err != nil {
		return "", 0, err
	}
	var ids []string
	for other, v := range e.st.Units {
		if other == id || v.Agency != u.Agency || v.Status != Available || v.Incident != "" || v.Emergency != "" {
			continue
		}
		if v.Type == "patrol" || v.Type == "security-supervisor" || v.Type == "site" {
			ids = append(ids, other)
		}
	}
	sort.Strings(ids)
	assigned := 0
	// One restricted unit must not block all other responders.
	for _, other := range ids {
		if err := e.dispatchLocked(centralActor(key+"-"+other), number, []string{other}, nil, MissedChecks, "", ""); err != nil {
			continue
		}
		assigned++
	}
	if assigned < len(ids) {
		return number, assigned, fmt.Errorf("assigned %d of %d units", assigned, len(ids))
	}
	return number, assigned, nil
}
