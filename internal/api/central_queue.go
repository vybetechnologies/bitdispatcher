package api

import "strings"
import "github.com/biodream-llc/bitdispatcher/internal/cad"

// Restrict telephone status to the persisted call. Never give an ETA,
// expose other calls or assume that a previously assigned unit is responding.
func centralQueueReply(st *cad.State, number string) string {
	j := st.Incidents[number]
	if j == nil || j.CreatedBy != "Central" || j.Type != "PATROL" || j.Priority != 4 {
		return ""
	}
	if j.Status == cad.Active {
		for _, a := range j.Units {
			if a.Cleared.IsZero() && activeRadioCall(st, a.Unit) == number {
				if !a.OnScene.IsZero() {
					return "An assigned security unit has reported being on scene. Do not give an ETA."
				}
				if !a.Acked.IsZero() {
					return "A security unit acknowledged this assignment. Arrival is not confirmed. Do not give an ETA."
				}
				return "A security unit was assigned. Arrival and acknowledgment are not confirmed. Do not give an ETA."
			}
		}
	}
	if j.Status == cad.Pending {
		return "Your request is logged and waiting for assignment. No officer is confirmed. Higher priority calls may affect the wait. There is no reliable time estimate. Do not promise a response time."
	}
	return ""
}

// Suppress only routine logging acknowledgments on unrelated calls.
// Safety checks, assignment messages, emergency traffic and explicit queries
// continue over their normal paths.
func holdRoutineCopy(st *cad.State, number string) bool {
	j := st.Incidents[number]
	if j == nil || j.Status == cad.Closed || j.Priority <= 1 {
		return false
	}
	for _, k := range st.Incidents {
		if k.Priority == 1 && (k.Status == cad.Active || k.Status == cad.Pending) {
			return true
		}
	}
	return false
}

func vehicleSimilarity(a, b cad.Vehicle) string {
	clean := func(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), "")) }
	x, y := clean(a.Plate), clean(b.Plate)
	if clean(a.State) != "" && clean(b.State) != "" && clean(a.State) != clean(b.State) {
		return ""
	}
	if x == "UNKNOWN" || y == "UNKNOWN" || x == "NONE" || y == "NONE" {
		return ""
	}
	if x == y && len(x) >= 4 {
		return "matching plate text"
	}
	same := func(x, y string) bool { return clean(x) != "" && clean(x) == clean(y) && clean(x) != "UNKNOWN" }
	model := same(a.Model, b.Model)
	color := same(a.Color, b.Color)
	if (a.PlateCondition == "partial" && len(x) >= 2 && strings.Contains(y, x) || b.PlateCondition == "partial" && len(y) >= 2 && strings.Contains(x, y)) && model && color {
		return "partial plate, model and color"
	}
	if x != "" && y != "" && x != y {
		return ""
	}
	if model && color && same(a.Make, b.Make) {
		return "similar make, model and color"
	}
	return ""
}
