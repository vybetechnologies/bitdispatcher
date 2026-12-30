package api

import (
	"cmp"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"github.com/biodream-llc/bitdispatcher/internal/geo"
	"net/http"
	"slices"
	"strings"
	"time"
)

type pictureRow struct {
	Linked               bool
	Number, Type, Status string
	Priority             int
	Created              time.Time
	Match                []string
	Assigned             int
}
type picture struct {
	Brief  string
	Board  []pictureRow
	Review []string
	AsOf   time.Time
}

func nearby(j *cad.Incident, lat, lon float64) float64 {
	if j.Location == nil || j.Location.Lat == nil || j.Location.Lon == nil {
		return -1
	}
	return geo.Distance(*j.Location.Lat, *j.Location.Lon, lat, lon)
}
func similarities(j, k *cad.Incident) []string {
	var out []string
	if j.Location != nil && k.Location != nil {
		if a := centralAddress(j.Location.Address); a != "" && a == centralAddress(k.Location.Address) {
			out = append(out, "same address")
		} else if k.Location.Lat != nil && k.Location.Lon != nil {
			if m := nearby(j, *k.Location.Lat, *k.Location.Lon); m >= 0 && m <= 250 {
				out = append(out, "within 250 m")
			}
		}
	}
	if j.Caller != nil && k.Caller != nil && len(j.Caller.Callback) >= 7 && j.Caller.Callback == k.Caller.Callback {
		out = append(out, "same callback")
	}
	for _, a := range j.Persons {
		if a.RecordID == "" {
			continue
		}
		if slices.ContainsFunc(k.Persons, func(b cad.Person) bool { return a.RecordID == b.RecordID }) {
			out = append(out, "same local person record")
			break
		}
	}
	for _, v := range j.Vehicles {
		for _, w := range k.Vehicles {
			if why := vehicleSimilarity(v, w); why != "" {
				return append(out, why)
			}
		}
	}
	return out
}

// Don't block priority traffic on an NWS fetch. Only describe regional coverage.
func (s *Server) regionalWeather(now time.Time) string {
	if !s.weather.mu.TryLock() {
		return "Weather updating."
	}
	defer s.weather.mu.Unlock()
	f := s.weather.feed
	if f.Stale || f.Checked.IsZero() || now.Sub(f.Checked) > 10*time.Minute {
		return "Weather unavailable."
	}
	for _, a := range f.Features {
		if weatherActive(a.Properties, now) {
			return "Regional weather alert. Check map for coverage."
		}
	}
	return ""
}
func buildPicture(st *cad.State, j *cad.Incident, now time.Time, weather string) picture {
	p := picture{AsOf: now, Board: []pictureRow{}, Review: []string{}}
	name := j.Type
	if t := st.CallTypes[name]; t != nil {
		name = t.Name
	}
	parts := []string{fmt.Sprintf("%s. Priority %d.", name, j.Priority), radioWarnings(st, j)}
	if j.Caller == nil || j.Caller.Callback == "" {
		parts = append(parts, "Callback unknown.")
	}
	if !j.LocVerified {
		parts = append(parts, "Verify location.")
	}
	if len(j.Persons)+len(j.Vehicles) > 0 {
		parts = append(parts, fmt.Sprintf("%d people and %d vehicles listed.", len(j.Persons), len(j.Vehicles)))
	}
	for _, a := range j.Units {
		if !a.Cleared.IsZero() {
			continue
		}
		u := st.Units[a.Unit]
		if u == nil || u.Incident != j.Number {
			continue
		}
		line := centralSpell(a.Unit) + " " + u.Status
		if u.Emergency != "" {
			line += " emergency"
		}
		if pos := u.Position; pos != nil && !pos.At.After(now) && now.Sub(pos.At) < 2*time.Minute {
			if m := nearby(j, pos.Lat, pos.Lon); m >= 0 {
				line += fmt.Sprintf(", about %.1f kilometers from scene", m/1000)
			}
		}
		parts = append(parts, line+".")
	}
	rows := st.RadioLog[j.Number]
	for _, r := range rows {
		if r.Strain && now.Sub(r.At) < 5*time.Minute {
			p.Review = append(p.Review, r.Unit+" · "+r.At.In(radioZone).Format("15:04")+" · Machine-detected fast speech and loud peaks. Verify welfare. No automatic action from this cue.")
		}
	}
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		parts = append(parts, "Last radio, "+last.At.In(radioZone).Format("15 04")+", "+last.Summary+".")
	}
	for _, c := range st.ClosuresInForce(now) {
		near := c.Incident == j.Number
		if c.Center != nil {
			m := nearby(j, c.Center[0], c.Center[1])
			near = near || m >= 0 && m <= c.Radius+500
		}
		for _, pt := range c.Line {
			if m := nearby(j, pt[1], pt[0]); m >= 0 && m <= 500 {
				near = true
				break
			}
		}
		if near {
			parts = append(parts, "Road closure. Review map.")
			break
		}
	}
	matches := 0
	for _, k := range st.Incidents {
		if k.Status == cad.Closed && !st.IncidentLinks[j.Number][k.Number] {
			continue
		}
		row := pictureRow{Linked: st.IncidentLinks[j.Number][k.Number], Number: k.Number, Type: k.Type, Priority: k.Priority, Created: k.Created, Status: k.Status}
		for _, a := range k.Units {
			if a.Cleared.IsZero() {
				row.Assigned++
			}
		}
		if k.Number != j.Number {
			row.Match = similarities(j, k)
			if len(row.Match) > 0 {
				matches++
			}
		}
		p.Board = append(p.Board, row)
	}
	slices.SortFunc(p.Board, func(a, b pictureRow) int {
		return cmp.Or(cmp.Compare(a.Priority, b.Priority), a.Created.Compare(b.Created), strings.Compare(a.Number, b.Number))
	})
	if matches > 0 {
		parts = append(parts, fmt.Sprintf("%d possible related calls. Verify with dispatch.", matches))
	}
	if weather != "" {
		parts = append(parts, weather)
	}
	p.Brief = strings.Join(parts, " ")
	return p
}
func (s *Server) pictureRoute() {
	s.handle("POST /api/central/link/{number}", auth.Supervisor, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		var x struct {
			Other  string
			Linked bool
		}
		if !readJSON(w, r, &x) {
			return
		}
		if err := s.Eng.SetIncidentLink(a, r.PathValue("number"), x.Other, x.Linked); err != nil {
			fail(w, 400, "Unable to change incident link")
			return
		}
		writeJSON(w, 200, true)
	})
	s.handle("GET /api/central/picture/{number}", auth.Dispatcher, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		w.Header().Set("Cache-Control", "private, no-store")
		now := time.Now()
		weather := s.regionalWeather(now)
		var p picture
		s.Eng.Read(func(st *cad.State) {
			if j := st.Incidents[r.PathValue("number")]; j != nil {
				p = buildPicture(st, j, now, weather)
			}
		})
		if p.Brief == "" {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, 200, p)
	})
}
func (s *Server) radioPicture(unit, id string) string {
	now := time.Now()
	weather := s.regionalWeather(now)
	var number, brief string
	s.Eng.Read(func(st *cad.State) {
		number = activeRadioCall(st, unit)
		if number != "" {
			brief = buildPicture(st, st.Incidents[number], now, weather).Brief
		}
	})
	if number == "" {
		return "Central. No active assignment."
	}
	if err := s.Eng.RecordPicture(unit, number, id, brief); err != nil {
		return "Central. Recheck your assignment."
	}
	return "Central. " + brief
}

func linkedNotices(st *cad.State, j *cad.Incident, sender string, start, now time.Time) []map[string]string {
	var notices []map[string]string
	// One directed notice for the current relationship state, never a transcript.
	for i := len(j.Timeline) - 1; i >= 0; i-- {
		v := j.Timeline[i]
		if v.At.Before(start) || now.Sub(v.At) > 90*time.Second {
			break
		}
		if v.Kind == "incident-link" || v.Kind == "incident-unlink" {
			notices = append(notices, map[string]string{"id": fmt.Sprintf("relationship-%s-%d", sender, v.Seq), "to": sender, "text": "Central. Incident links updated. Check CAD."})
			break
		}
	}
	for n := range st.IncidentLinks[j.Number] {
		k := st.Incidents[n]
		if k == nil || k.Status == cad.Closed {
			continue
		}
		rows := st.RadioLog[n]
		if len(rows) == 0 {
			continue
		}
		last := rows[len(rows)-1]
		if last.Urgent && !last.At.Before(start) && now.Sub(last.At) <= 90*time.Second {
			notices = append(notices, map[string]string{"id": "related-safety-" + sender + "-" + last.ID, "to": sender, "text": "Central. Urgent update on a linked incident. Check CAD."})
		}
	}
	return notices
}
