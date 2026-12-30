package api

import (
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"slices"
	"strings"
	"time"
)

type dispatchUpdate struct {
	user, unit, number, kind, text string
	expires, revision              time.Time
}

func (d *centralDesk) dispatchRequest(s *Server, sender, unit, id, cmd, text string) string {
	const unavailable = "Central. No change. Check MDT or contact dispatch."
	user := d.config.Accounts[sender]
	if user == "" || unit == "" || s.Auth.MDTUnitFor(user) != unit || d.seen["dispatch-"+id] {
		return unavailable
	}
	allowed := false
	for _, u := range s.Auth.List() {
		if u.Username == user && !u.Disabled && !u.Demo && slices.Contains(u.Duties, auth.DutyField) {
			allowed = true
		}
	}
	if !allowed {
		return unavailable
	}
	d.seen["dispatch-"+id] = true
	if cmd == "desk-picture" {
		if d.config.Mode != "live" || s.centralDutyUnits()[unit] != user {
			return unavailable
		}
		return s.radioPicture(unit, id)
	}
	if d.updates == nil {
		d.updates = map[string]dispatchUpdate{}
	}
	old := d.updates[sender]
	delete(d.updates, sender)
	var number, status, summary string
	var revision time.Time
	s.Eng.Read(func(st *cad.State) {
		u := st.Units[unit]
		if u == nil {
			return
		}
		status = u.Status
		number = activeRadioCall(st, unit)
		if number == "" {
			return
		}
		in := st.Incidents[number]
		revision = in.Updated
		name := in.Type
		if ct := st.CallTypes[in.Type]; ct != nil {
			name = ct.Name
		}
		summary = fmt.Sprintf("Call %s. %s. Priority %d. Check MDT for details.", centralSpell(number), name, in.Priority)
	})
	if status == "" {
		return unavailable
	}
	prefix := centralSpell(unit) + ", Central. "
	if cmd == "desk-status" {
		return prefix + "CAD status " + status + "."
	}
	if cmd == "desk-assignment" {
		if summary == "" {
			summary = "No active assignment."
		}
		return prefix + summary
	}
	if d.config.Mode != "live" {
		return "Simulation only. No change."
	}
	if cmd == "desk-cancel" {
		return "Central. Update cancelled."
	}
	if number == "" {
		return unavailable
	}
	switch cmd {
	case "desk-note", "desk-close":
		kind := strings.TrimPrefix(cmd, "desk-")
		action := "Close routine call as handled"
		if kind == "note" {
			text = strings.TrimSpace(text)
			if text == "" || len(text) > 180 {
				return unavailable
			}
			action = "Add note. " + text
		}
		d.updates[sender] = dispatchUpdate{user, unit, number, kind, text, time.Now().Add(45 * time.Second), revision}
		return prefix + "Call " + centralSpell(number) + ". " + action + ". Say Central confirm update or Central cancel update."
	case "desk-confirm":
		if old.user != user || old.unit != unit || old.number != number || !time.Now().Before(old.expires) {
			return unavailable
		}
		if s.Eng.CentralUpdate(id, unit, number, old.kind, old.text, old.revision) != nil {
			return unavailable
		}
		if old.kind == "note" {
			return prefix + "Note saved."
		}
		return prefix + "Routine call closed. In service."
	}
	return unavailable
}
