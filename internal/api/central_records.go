package api

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

type radioCheck struct {
	user, unit, call  string
	expires           time.Time
	confirmed, direct bool
	q                 mdtLookupQuery
}

func activeRadioCall(st *cad.State, unit string) string {
	u := st.Units[unit]
	if u == nil || u.Incident == "" {
		return ""
	}
	in := st.Incidents[u.Incident]
	if in == nil || in.Status == cad.Closed {
		return ""
	}
	for _, as := range in.Units {
		if as.Unit == unit && as.Cleared.IsZero() {
			return u.Incident
		}
	}
	return ""
}
func checkPrompt(q mdtLookupQuery) string {
	switch q.Kind {
	case "person":
		if _, err := time.Parse("2006-01-02", q.DOB); err == nil && regexp.MustCompile("^[a-zA-Z]{2,30}( [a-zA-Z]{1,30}){1,3}$").MatchString(q.Name) && q.Plate+q.State+q.VIN == "" {
			return q.Name + ", birth date " + q.DOB
		}
	case "vehicle":
		if q.Name+q.DOB+q.VIN == "" && regexp.MustCompile("^[A-Z]{2}$").MatchString(q.State) && regexp.MustCompile("^[A-Z0-9]{2,10}$").MatchString(q.Plate) {
			return centralSpell(q.State) + " plate " + centralSpell(q.Plate)
		}
	}
	return ""
}

// Check the mapped account, not the selected MDT duty or a spoken identifier.
func (s *Server) radioAccess(user, unit string) (field, admin bool) {
	if user == "" || unit == "" {
		return false, false
	}
	for _, u := range s.Auth.List() {
		if u.Username == user && u.MDTUnit == unit && !u.Disabled && !u.Demo && slices.Contains(u.Duties, auth.DutyField) {
			return true, u.Role == auth.Admin && slices.Contains(u.Duties, auth.DutyAdmin)
		}
	}
	return false, false
}
func (d *centralDesk) records(s *Server, sender, unit, code string, q mdtLookupQuery, id string, direct bool) string {
	const unavailable = "Central. Check unavailable. Use MDT or contact dispatch."
	user := d.config.Accounts[sender]
	if user == "" || d.config.Mode != "live" || s.Auth.MDTUnitFor(user) != unit || d.seen["check-"+id] {
		return unavailable
	}
	d.seen["check-"+id] = true
	allowed, admin := s.radioAccess(user, unit)
	if !allowed {
		return unavailable
	}
	if d.checks == nil {
		d.checks = map[string]radioCheck{}
	}
	c := d.checks[sender]
	if code == "records-help" && !c.confirmed && c.user == user && c.direct == direct && time.Now().Before(c.expires) {
		return "Central. Check pending. Say confirm check or cancel check."
	}
	if code != "records-confirm" {
		delete(d.checks, sender)
	}
	if code == "records-person" {
		return "Central. Say Central, person, full name, date of birth, then eight digits. Month, day, year."
	}
	if code == "records-plate" {
		return "Central. Say Central, run plate, state, then the plate using phonetics."
	}
	if code == "records-help" {
		return "Central. Say Central, run person with name and birth date, or run plate with state and plate."
	}
	if code == "records-cancel" {
		return "Central. Check cancelled."
	}
	var call string
	s.Eng.Read(func(st *cad.State) { call = activeRadioCall(st, unit) })
	if call == "" && !admin {
		return "Central. Records check requires an active call. No search performed."
	}
	now := time.Now()
	if code == "records-start" {
		prompt := checkPrompt(q)
		if prompt == "" {
			return "Central. Repeat the full name and birth date, or state and plate."
		}
		q.Purpose = "assigned-call"
		if call == "" {
			q.Purpose = "admin-unassigned"
		}
		d.checks[sender] = radioCheck{user, unit, call, now.Add(60 * time.Second), false, direct, q}
		return "Central. LAS records only. " + prompt + ". Say confirm check, or cancel check."
	}
	if code != "records-confirm" || c.direct != direct || c.confirmed || c.user != user || c.unit != unit || c.call != call || !now.Before(c.expires) {
		return unavailable
	}
	hits, ok := s.radioHits(c, cad.Actor{User: user, Duty: auth.DutyField, Role: auth.Field})
	if !ok {
		return unavailable
	}
	c.confirmed = true
	c.expires = now.Add(2 * time.Minute)
	d.checks[sender] = c
	return radioSummary(hits, len(s.radioBOLOs(c)) > 0, s.Eng.Now())
}
func (s *Server) radioBOLOs(c radioCheck) []*cad.BOLO {
	var out []*cad.BOLO
	now := s.Eng.Now()
	s.Eng.Read(func(st *cad.State) {
		u := st.Units[c.unit]
		if u == nil || activeRadioCall(st, c.unit) != c.call {
			return
		}
		for _, b := range st.ActiveBOLOs(now) {
			if len(b.Disciplines) > 0 && !slices.Contains(b.Disciplines, discOf(st, u.Type)) {
				continue
			}
			if c.q.Kind == "person" && lookupName(b.Person) == lookupName(c.q.Name) || c.q.Kind == "vehicle" && lookupID(b.Plate) == c.q.Plate {
				out = append(out, b)
			}
		}
	})
	return out
}
func radioSummary(hits []mdtLookupHit, bolo bool, now time.Time) string {
	parts := []string{"Central."}
	if bolo {
		parts = append(parts, "Possible active LAS B O L O. Verify identity.")
	}
	if len(hits) == 0 {
		return strings.Join(parts, " ") + " No exact local record. Not a clearance."
	}
	if len(hits) > 1 {
		return strings.Join(parts, " ") + " Multiple possible records. Check warnings and warrants in M D T before relying on a match."
	}
	h := hits[0]
	parts = append(parts, "Possible LAS match.")
	var labels []string
	add := func(name string) {
		name = strings.Join(strings.Fields(name), " ")
		if name != "" && !slices.Contains(labels, name) {
			labels = append(labels, name)
		}
	}
	if h.Safety {
		add("Officer safety flag")
	}
	for _, f := range h.Flags {
		if f != nil {
			add(f.Title)
		}
	}
	for _, v := range h.Cautions {
		add(v.Type)
	}
	if p := h.Person; p != nil {
		if p.SafetyNote != nil {
			add(p.SafetyNote.Title)
		}
		for _, v := range p.Cautions {
			add(v.Type)
		}
		if p.AgencyEmployee {
			add("LAS employee")
		}
		if p.RegisteredSexOffender {
			add("Registered offender label")
		}
		count := 0
		today := now.UTC().Format("2006-01-02")
		for _, w := range p.Warrants {
			if w.Status == "active" && (w.Expires == "" || w.Expires >= today) && (w.Issued == "" || w.Issued <= today) {
				count++
			}
		}
		if count > 0 {
			parts = append(parts, fmt.Sprintf("Local warrants marked active, %d. Confirm with issuing agency.", count))
		} else if len(p.Warrants) > 0 {
			parts = append(parts, "Warrant history. None marked current locally.")
		} else {
			parts = append(parts, "No local warrant listed.")
		}
	}
	if len(labels) > 0 {
		parts = append(parts, "Flags and labels.")
		for i, label := range labels {
			if i >= 4 || len(label) > 65 {
				parts = append(parts, "Additional labels in M D T.")
				break
			}
			parts = append(parts, label+".")
		}
	}
	return strings.Join(parts, " ") + " Verify details in M D T."
}
func (s *Server) radioHits(c radioCheck, a cad.Actor) ([]mdtLookupHit, bool) {
	allowed, admin := s.radioAccess(c.user, c.unit)
	if !allowed || (c.call == "" && (!admin || c.q.Purpose != "admin-unassigned")) {
		return nil, false
	}
	hits := []mdtLookupHit{}
	ok := false
	now := s.Eng.Now()
	s.Eng.Read(func(st *cad.State) {
		if st.Units[c.unit] == nil || activeRadioCall(st, c.unit) != c.call {
			return
		}
		ok = true
		all, _ := s.localLookup(st, c.unit, a, c.q, now)
		for _, h := range all {
			if c.q.Kind == "vehicle" && lookupID(h.Plate) == c.q.Plate || c.q.Kind == "person" && (lookupName(h.Name) == lookupName(c.q.Name) || h.Person != nil && h.Person.First != "" && h.Person.Last != "" && lookupName(h.Person.First+" "+h.Person.Last) == lookupName(c.q.Name)) && h.DOB == c.q.DOB {
				hits = append(hits, h)
			}
		}
	})
	if ok {
		raw, _ := json.Marshal(c.q)
		s.Eng.Record(a, cad.EvSearched, map[string]any{"kind": "central-local-" + c.q.Kind, "incident": c.call, "unit": c.unit, "purpose": c.q.Purpose, "queryHash": fmt.Sprintf("%x", sha256.Sum256(raw)), "results": len(hits)})
	}
	return hits, ok
}
func (d *centralDesk) recordRoute(s *Server) {
	s.handle("POST /api/mdt/central-check", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		unit, ok := s.mdtUnit(w, r, se)
		if !ok {
			return
		}
		d.Lock()
		defer d.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		for sender, c := range d.checks {
			if d.config.Mode != "live" || !c.confirmed || c.user != se.Username || d.config.Accounts[sender] != c.user || c.unit != unit || !time.Now().Before(c.expires) {
				continue
			}
			hits, ok := s.radioHits(c, a)
			if !ok {
				break
			}
			writeJSON(w, 200, map[string]any{"centralQuery": c.q, "bolos": s.radioBOLOs(c), "kind": c.q.Kind, "items": hits, "more": false, "source": "Central · exact LAS matches", "searchedAt": s.Eng.Now().UTC()})
			return
		}
		fail(w, 404, "No recent Central check")
	})
}
