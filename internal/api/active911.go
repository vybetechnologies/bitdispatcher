package api

import (
	"context"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"github.com/biodream-llc/bitdispatcher/internal/paging"
	"log/slog"
	"net/mail"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

func activePage(st *cad.State, n cad.Notice, now time.Time) paging.Page {
	clean := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	p := paging.Page{ID: fmt.Sprintf("las-active911-%d", n.Seq)}
	switch n.Type {
	case cad.EvIncDispatch:
		p.Subject = "LAS Security Dispatch"
		p.Incident = clean(n.Inc)
		p.Text = "Open CAD for dispatch details."
		if n.DispatchUnits != "" {
			p.Units = []string{clean(n.DispatchUnits)}
		}
		if j := st.Incidents[n.Inc]; j != nil {
			p.Priority = j.Priority
			if l := j.Location; l != nil {
				p.Address = clean(l.Address)
				if p.Address == "" && l.Lat != nil && l.Lon != nil {
					lat, lon := *l.Lat, *l.Lon
					p.Lat, p.Lon = &lat, &lon
				}
			}
		}
	case cad.EvEmergency:
		p.Subject = "LAS OFFICER EMERGENCY"
		p.Priority = 1
		p.Incident = fmt.Sprintf("EM-%d", n.Seq)
		p.Text = "Check CAD and confirm officer location immediately."
		if n.Unit != "" {
			p.Units = []string{clean(n.Unit)}
		}
		if u := st.Units[n.Unit]; u != nil && u.Position != nil {
			pos := u.Position
			if age := now.Sub(pos.At); age >= 0 && age < 2*time.Minute && (pos.Lat != 0 || pos.Lon != 0) {
				lat, lon := pos.Lat, pos.Lon
				p.Lat, p.Lon = &lat, &lon
			}
		}
	case cad.EvCivilAlert:
		p.Subject = "LAS Civil Service safety alert"
		p.Incident = fmt.Sprintf("CS-ALERT-%d", n.Seq)
		p.Priority = 1
		p.Text = "Open Civil dispatch immediately. Verify the server's location and safety."
	case cad.EvCivil:
		if n.CivilIntake != "" {
			p.Subject = "LAS Civil job awaiting assignment"
			p.Incident = clean(n.CivilIntake)
			p.Text = "Open Civil dispatch to assign the job."
			return p
		}
		if n.CivilAssignment == "" {
			return paging.Page{}
		}
		p.Subject = "LAS Civil Assignment"
		p.Incident = clean(n.CivilAssignment)
		p.Text = "Check your assigned jobs in Civil Service."
	default:
		return paging.Page{}
	}
	return p
}
func (s *Server) activeAlert(ctx context.Context, to string) func(cad.Notice) {
	if to == "" || s.isTraining || !s.LAS {
		return nil
	}
	addr, err := mail.ParseAddress(to)
	if err != nil || addr.Address != to || !strings.HasSuffix(to, "@alert.active911.com") {
		slog.Error("Invalid Active911 destination")
		return nil
	}
	// A slow dispatch delivery must not hold up emergency pages or CAD writes.
	routes := readActiveRoutes(os.Getenv("LAS_ACTIVE911_USERS"), os.Getenv("LAS_ACTIVE911_MANAGEMENT"))
	normal, urgent := make(chan cad.Notice, 128), make(chan cad.Notice, 32)
	deliver := func(q <-chan cad.Notice) {
		for {
			select {
			case <-ctx.Done():
				return
			case n := <-q:
				users := s.Auth.List()
				var targets map[string]string
				var base paging.Page
				s.Eng.Read(func(st *cad.State) { targets = routes.targets(n, users, st); base = activePage(st, n, time.Now()) })
				if len(targets) == 0 || base.Subject == "" {
					slog.Warn("Active911 page skipped: no matching recipient", "seq", n.Seq)
					continue
				}
				for prefix, unit := range targets {
					p := base
					if n.Type == cad.EvIncDispatch {
						p.Units = []string{unit}
					}
					p.ID += "-" + prefix
					for attempt := 0; attempt < 3; attempt++ {
						if ctx.Err() != nil {
							return
						}
						err := s.mailer.sendOnce(ctx, prefix+to, p.Subject, paging.Active911Message(p), "", "", p.ID)
						if err == nil {
							break
						}
						slog.Warn("Active911 delivery failed", "id", p.ID, "attempt", attempt+1)
						if attempt < 2 {
							select {
							case <-ctx.Done():
								return
							case <-time.After(time.Duration(attempt+1) * time.Second):
							}
						}
					}
				}
			}
		}
	}
	go deliver(urgent)
	go deliver(normal)
	slog.Info("LAS Active911 targeted paging enabled", "personal_routes", len(routes.people), "management", routes.management != "")
	return func(n cad.Notice) {
		if n.Type != cad.EvIncDispatch && n.Type != cad.EvEmergency && n.Type != cad.EvCivilAlert && n.CivilAssignment == "" && n.CivilIntake == "" {
			return
		}
		q := normal
		if n.Type == cad.EvEmergency || n.Type == cad.EvCivilAlert {
			q = urgent
		}
		select {
		case q <- n:
		default:
			slog.Error("Active911 queue full", "seq", n.Seq)
		}
	}
}

// Each prefix identifies a locked, single-member Active911 group. Never
// route a missing or ambiguous assignment to the agency-wide base address.
type activeRoutes struct {
	people     map[string]string
	management string
}

func readActiveRoutes(raw, management string) activeRoutes {
	r := activeRoutes{people: map[string]string{}}
	valid := regexp.MustCompile("^[A-Z]{2,3}$").MatchString
	if valid(management) {
		r.management = management
	}
	used := map[string]bool{management: true}
	for _, entry := range strings.Fields(raw) {
		user, prefix, ok := strings.Cut(entry, "=")
		if !ok || user == "" || !valid(prefix) || used[prefix] || r.people[user] != "" {
			slog.Error("Invalid Active911 personal routing configuration")
			r.people = nil
			return r
		}
		used[prefix] = true
		r.people[user] = prefix
	}
	return r
}
func (r activeRoutes) targets(n cad.Notice, users []auth.Public, st *cad.State) map[string]string {
	out := map[string]string{}
	if n.Type == cad.EvEmergency || n.Type == cad.EvCivilAlert || n.CivilIntake != "" {
		if r.management != "" {
			out[r.management] = ""
		}
		return out
	}
	for _, u := range users {
		prefix := r.people[u.Username]
		if prefix == "" || u.Disabled || u.Demo {
			continue
		}
		switch n.Type {
		case cad.EvCivil:
			job := st.Civil.Jobs[n.CivilAssignment]
			if n.CivilUser == u.Username && job != nil && job.Assigned == u.Username && job.Status == "Assigned" {
				out[prefix] = ""
			}
		case cad.EvIncDispatch:
			unit := u.MDTUnit
			if unit == "" || !slices.Contains(strings.Split(n.DispatchUnits, ", "), unit) {
				continue
			}
			if j := st.Incidents[n.Inc]; j != nil {
				for _, a := range j.Units {
					if a.Unit == unit && a.Cleared.IsZero() {
						out[prefix] = unit
					}
				}
			}
		}
	}
	return out
}
