package api

import (
	"context"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"github.com/biodream-llc/bitdispatcher/internal/paging"
	"log/slog"
	"net/mail"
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
	case cad.EvCivil:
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
	normal, urgent := make(chan paging.Page, 128), make(chan paging.Page, 32)
	deliver := func(q <-chan paging.Page) {
		for {
			select {
			case <-ctx.Done():
				return
			case p := <-q:
				for attempt := 0; attempt < 3; attempt++ {
					if ctx.Err() != nil {
						return
					}
					err := s.mailer.sendOnce(ctx, to, p.Subject, paging.Active911Message(p), "", "", p.ID)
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
	go deliver(urgent)
	go deliver(normal)
	slog.Info("LAS Active911 dispatch enabled")
	return func(n cad.Notice) {
		if n.Type != cad.EvIncDispatch && n.Type != cad.EvEmergency && n.CivilAssignment == "" {
			return
		}
		var p paging.Page
		s.Eng.Read(func(st *cad.State) { p = activePage(st, n, time.Now()) })
		if p.Subject == "" {
			return
		}
		q := normal
		if n.Type == cad.EvEmergency {
			q = urgent
		}
		select {
		case q <- p:
		default:
			slog.Error("Active911 queue full", "id", p.ID)
		}
	}
}
