package cad

import (
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/ng911"
	"strings"
)

func centralActor(key string) Actor {
	return Actor{User: "Central", Role: "dispatcher", Duty: DutyDispatcher, ClientCommand: "central-" + key}
}

// CentralIntake binds a Vapi call ID to a single durable ledger entry, including
// when the provider retries the tool with a different tool-call ID.
func (e *Engine) CentralIntake(key string, n NewIncident, allow map[string]bool, confirmedStreet bool) (string, string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	a := centralActor("phone-" + key)
	if prior, ok := e.st.clientCommands[a.User+"|"+a.ClientCommand]; ok {
		return prior.Number, "", nil
	}
	number, err := e.createIncidentLocked(a, n)
	if err != nil || n.Type != "PATROL" || (!n.LocVerified && !confirmedStreet) || n.Priority != 4 || len(allow) == 0 {
		return number, "", err
	}
	in := e.st.Incidents[number]
	if in == nil || in.Status != Pending || in.Location == nil || (!in.Location.HasPoint() && (!confirmedStreet || strings.TrimSpace(in.Location.Address) == "")) {
		return number, "", nil
	}
	for _, other := range e.st.Incidents {
		if other.Number != number && other.Status != Closed && other.Location != nil && strings.EqualFold(other.Location.Address, n.Location.Address) {
			return number, "", nil
		}
	}
	rec, err := e.st.recommend(number, e.now(), nil, "Central")
	if err != nil {
		return number, "", err
	}
	for _, line := range rec.Lines {
		if line.Short > 0 {
			return number, "", nil
		}
	}
	unplotted := confirmedStreet && !in.Location.HasPoint() && len(rec.Warnings) == 1 && rec.Warnings[0] == noMapRanking
	if (len(rec.Warnings) > 0 && !unplotted) || len(rec.Units) != 1 {
		return number, "", nil
	}
	id := rec.Units[0]
	u := e.st.Units[id]
	if !allow[id] || u == nil || u.Status != Available || u.Incident != "" || u.Emergency != "" || u.Type != "patrol" {
		return number, "", nil
	}
	reason := "Central verified patrol"
	if unplotted {
		reason = "Central caller-confirmed address. No distance ranking."
	}
	if err = e.dispatchLocked(a, number, rec.Units, rec.Units, reason, rec.Plan, ""); err != nil {
		return number, "", err
	}
	return number, id, nil
}

// CentralRadio serializes the assignment check and command under the CAD lock.
// The radio transport supplies an authenticated account, never a spoken unit ID.
func (e *Engine) CentralRadio(key, unit, code, place string) (string, error) {
	a := centralActor("radio-" + key)
	if _, done := e.OfflineCommandResult(a.User, a.ClientCommand); done {
		return "Already logged.", nil
	}
	if code == "10-31" || code == "10-57" {
		_, err := e.RaiseEmergency(a, Emergency{Unit: unit, Alias: unit, ChannelName: "Central · Zello"})
		return "Emergency recorded in CAD. Use emergency procedures.", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.st.clientCommands[a.User+"|"+a.ClientCommand]; ok {
		return "Already logged.", nil
	}
	u := e.st.Units[unit]
	if u == nil || u.Emergency != "" {
		return "", fmt.Errorf("unit unavailable")
	}
	n := u.Incident
	in := e.st.Incidents[n]
	status := func(next string) error {
		incident := ""
		if Committed(next) {
			incident = n
		}
		_, err := e.write(a, EvUnitStatus, refs{Incident: n, Unit: unit}, statusData{Status: next, Prev: u.Status, PrevIncident: n, Incident: incident, Reason: "Central " + code})
		return err
	}
	note := func(text string) error {
		_, err := e.write(a, EvIncNote, refs{Incident: n, Unit: unit}, noteData{Text: unit + " · " + text})
		return err
	}
	switch code {
	case "10-04":
		if in != nil && Committed(u.Status) {
			_, err := e.write(a, EvUnitAcked, refs{Incident: n, Unit: unit}, map[string]string{"how": "Central radio"})
			return "Acknowledged.", err
		}
	case "10-77":
		if in != nil && u.Status == Dispatched {
			return "En route.", status(Enroute)
		}
	case "10-97":
		if in != nil && (u.Status == Enroute || u.Status == Dispatched) {
			return "On scene.", status(OnScene)
		}
	case "10-99":
		_, err := e.write(a, EvUnitChecked, refs{Incident: n, Unit: unit}, checkData{Status: u.Status, Note: "Central 10-99"})
		return "Status check logged.", err
	case "10-07":
		if n == "" {
			return "Out of service.", status(OutOfService)
		}
	case "10-10":
		if n == "" && u.Status == Available {
			if meal, ok := e.st.Settings.MarkOutType("MEAL"); ok && !meal.Retired && len(meal.Roles) == 0 && meal.Discipline == "" {
				_, err := e.write(a, EvUnitStatus, refs{Unit: unit}, statusData{Status: MarkedOut, Prev: u.Status, MarkOut: "MEAL", Reason: "Central 10-10"})
				return "Meal break.", err
			}
		}
	case "10-91", "10-92", "10-88":
		if in != nil && code == "10-88" && in.Type == "SITE" {
			return "Walkthrough logged.", note("10-88 walkthrough " + place)
		}
		if n != "" || u.Status != Available || strings.TrimSpace(place) == "" {
			break
		}
		kind := "PATROL"
		if code == "10-91" {
			kind = "SITE"
		}
		number, err := e.createIncidentLocked(a, NewIncident{Type: kind, Location: &ng911.Location{Address: place}, Narrative: unit + " · " + code + " via Central"})
		if err != nil {
			return "", err
		}
		if code == "10-92" {
			return "Patrol hit logged. In service.", e.closeIncidentLocked(a, number, "Handled", unit+" 10-92")
		}
		if err = e.dispatchLocked(a, number, []string{unit}, nil, "Officer initiated", "", ""); err != nil {
			return "", err
		}
		n = number
		return "Detail logged.", status(OnScene)
	case "10-08", "10-98":
		if code == "10-08" && n == "" {
			return "In service.", status(Available)
		}
		if in == nil || u.Status != OnScene {
			break
		}
		if code == "10-98" && in.Type == "SITE" {
			return "Walkthrough complete. Detail remains open.", note("10-98 walkthrough complete")
		}
		if !centralRoutine(in) || in.CreatedBy != "Central" || !((code == "10-08" && in.Type == "SITE") || (code == "10-98" && in.Type == "PATROL")) || len(in.Units) != 1 || in.Units[0].Unit != unit || in.Priority < 4 {
			break
		}
		return "Complete. In service.", e.closeIncidentLocked(a, n, "Handled", unit+" "+code)
	}
	return "", fmt.Errorf("command needs dispatcher review")
}
