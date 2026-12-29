package cad

import (
	"fmt"
	"strings"
	"time"
)

// CentralUpdate checks the assignment and the incident revision under the same
// lock as the write, so a delayed confirmation cannot modify another call.
func (e *Engine) CentralUpdate(id, unit, number, kind, text string, updated time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	a := centralActor("update-" + id)
	if _, ok := e.st.clientCommands[a.User+"|"+a.ClientCommand]; ok {
		return fmt.Errorf("already logged")
	}
	u := e.st.Units[unit]
	in := e.st.Incidents[number]
	if u == nil || u.Incident != number || u.Emergency != "" || in == nil || in.Status != Active || !in.Updated.Equal(updated) {
		return fmt.Errorf("assignment changed")
	}
	for _, as := range in.Units {
		if as.Unit != unit || !as.Cleared.IsZero() {
			continue
		}
		if kind == "note" && strings.TrimSpace(text) != "" && len(text) <= 180 {
			_, err := e.write(a, EvIncNote, refs{Incident: number, Unit: unit}, noteData{Text: unit + " · " + text})
			return err
		}
		if kind == "close" && u.Status == OnScene && centralRoutine(in) {
			return e.closeIncidentLocked(a, number, "Handled", unit+" confirmed routine completion")
		}
	}
	return fmt.Errorf("dispatcher review required")
}
func centralRoutine(in *Incident) bool {
	if in.Priority < 4 || len(in.Units) != 1 || len(in.Modifiers) > 0 || len(in.Persons) > 0 || len(in.Vehicles) > 0 || len(in.Reports) > 0 || (in.Type != "PATROL" && in.Type != "SITE") {
		return false
	}
	for _, entry := range in.Timeline {
		if entry.Priority {
			return false
		}
	}
	return true
}
