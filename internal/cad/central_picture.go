package cad

import "fmt"

func (e *Engine) RecordPicture(unit, number, id, brief string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	u, j := e.st.Units[unit], e.st.Incidents[number]
	if u == nil || u.Incident != number || j == nil || j.Status == Closed {
		return fmt.Errorf("assignment changed")
	}
	for _, a := range j.Units {
		if a.Unit == unit && a.Cleared.IsZero() {
			_, err := e.write(centralActor("picture-"+id), EvIncNote, refs{Unit: unit, Incident: number}, noteData{Brief: true, Text: "Brief prepared for " + unit + ". " + brief})
			return err
		}
	}
	return fmt.Errorf("no active assignment")
}

func (e *Engine) SetIncidentLink(a Actor, n, m string, linked bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if n == m || e.st.Incidents[n] == nil || e.st.Incidents[m] == nil {
		return fmt.Errorf("invalid incident pair")
	}
	if e.st.IncidentLinks[n][m] == linked {
		return nil
	}
	verb := "Linked"
	if !linked {
		verb = "Unlinked"
	}
	_, err := e.write(a, EvIncNote, refs{Incident: n}, noteData{Related: m, Unlink: !linked, Text: verb + " incidents " + n + " and " + m + "."})
	return err
}
