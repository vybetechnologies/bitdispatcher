package cad

import (
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/ledger"
	"math"
	"slices"
	"strings"
	"time"
)

const EvCivil = "civil.activity"
const EvCivilAlert = "civil.alert"

type CivilBoard struct {
	Jobs  map[string]*CivilJob
	Staff map[string]*CivilShift
	Seen  map[string]bool `json:"-"`
}
type CivilJob struct {
	IntakeID, Client                                                                                                                                 string
	Documents                                                                                                                                        []string
	ID, Assigned, Caption, Number, Court, Document, Deadline, Priority, Subject, DOB, Home, Work, Other, Vehicle, Instructions, Safety, Tasks, Photo string
	Lat, Lon, Fee, Commission                                                                                                                        float64
	Status                                                                                                                                           string
	Revision                                                                                                                                         int
	History                                                                                                                                          []CivilAction
}
type CivilShift struct {
	Duty       string
	GPS        *CivilPoint
	Due        time.Time
	Alert, Job string
	History    []CivilAction
}
type CivilPoint struct {
	Lat, Lon, Accuracy float64
	At                 time.Time
}
type CivilAction struct {
	Key, Kind, User, Job, Result, Note, Photo, By string
	Revision, Minutes                             int
	Miles, Fuel                                   float64
	At, Captured                                  time.Time
	GPS                                           *CivilPoint
	Details                                       *CivilJob `json:",omitempty"`
}

func (j *CivilJob) ActiveFor(user string) bool {
	return j != nil && j.Assigned == user && j.Status == "Accepted"
}

func (e *Engine) Civil(a Actor, x CivilAction, manager bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := &e.st.Civil
	if len(x.Key) < 8 || len(x.Key) > 100 || len(x.Note) > 5000 || len(x.Result) > 150 || x.Miles < 0 || x.Fuel < 0 || x.Miles > 5000 || x.Fuel > 5000 {
		return problem("input", "check the entry")
	}
	if b.Seen[a.User+"|"+x.Key] {
		return nil
	}
	if x.GPS != nil && (x.GPS.At.IsZero() || x.GPS.Lat < -90 || x.GPS.Lat > 90 || x.GPS.Lon < -180 || x.GPS.Lon > 180 || x.GPS.Accuracy < 0 || x.GPS.At.After(e.now().Add(time.Minute))) {
		return problem("gps", "invalid location")
	}
	x.At = time.Time{}
	x.By = ""
	if !manager {
		x.User = a.User
	}
	if x.User == "" {
		return problem("user", "select a process server")
	}
	j := b.Jobs[x.Job]
	sh := b.Staff[x.User]
	if sh == nil {
		sh = &CivilShift{Duty: "Off Duty"}
	}
	if !manager && slices.Contains([]string{"Panic", "Backup", "Location", "Duty", "Check out", "Equipment", "Vehicle", "Message"}, x.Kind) {
		x.Job = ""
	}
	if x.Kind != "Attempt" && x.Kind != "Location" && x.Kind != "Panic" && x.Kind != "Backup" && x.Kind != "Check in" {
		x.GPS = nil
	}
	if x.Kind == "Delivery" && !manager {
		return problem("role", "unavailable")
	}
	if x.Kind != "Assign" {
		x.Details = nil
	}
	if x.Kind != "Attempt" && x.Kind != "Document" {
		x.Photo = ""
	}
	event := EvCivil
	switch x.Kind {
	case "Assign":
		d := x.Details
		if !manager || d == nil || d.Assigned != x.User || strings.TrimSpace(d.Subject) == "" || strings.TrimSpace(d.Home) == "" || strings.TrimSpace(d.Caption) == "" || d.Document == "" || !validDate(d.Deadline) || d.Fee < 0 || d.Fee > 1e9 || d.Lat < -90 || d.Lat > 90 || d.Lon < -180 || d.Lon > 180 {
			return problem("job", "check subject, caption, address, deadline, document and assignment")
		}
		d.History = nil
		d.IntakeID, d.Client, d.Documents = "", "", nil
		d.Status = "Assigned"
		d.Revision = 1
		if x.Job != "" {
			if j == nil || j.Revision != x.Revision || j.Status == "Served" || j.Status == "Returned" {
				return problem("job", "refresh the job before editing")
			}
			d.IntakeID, d.Client, d.Documents = j.IntakeID, j.Client, j.Documents
			if j.IntakeID != "" {
				d.Fee = j.Fee
			}
			d.Revision = j.Revision + 1
			if j.Assigned == d.Assigned && j.Status == "Accepted" {
				d.Status = j.Status
			}
		} else {
			x.Job = fmt.Sprintf("CS-%05d", len(b.Jobs)+1)
		}
		d.Fee = math.Round(d.Fee*100) / 100
		d.Commission = serviceCommission(d.Fee)
		d.ID = x.Job
		x.Result = x.User
	case "Delivery":
		if !manager || j == nil || j.Status != "Served" {
			return problem("job", "unavailable")
		}
	case "Certification", "Resolve", "Overdue", "Milestone":
		if !manager {
			return problem("role", "supervisor required")
		}
		if x.Kind == "Milestone" && (x.Minutes < 1 || x.Minutes > 100000) {
			return problem("goal", "choose a served-job goal")
		}
		if x.Kind == "Overdue" {
			if sh.Due.IsZero() || sh.Due.After(e.now()) {
				return nil
			}
			event = EvCivilAlert
		}
	case "Message":
		if strings.TrimSpace(x.Note) == "" {
			return problem("note", "enter a message")
		}
	case "Duty", "Location", "Check in", "Check out", "Panic", "Backup", "Equipment", "Vehicle":
		if manager {
			return problem("role", "process server required")
		}
		switch x.Kind {
		case "Duty":
			if !slices.Contains([]string{"Available", "Serving", "Off Duty"}, x.Result) {
				return problem("duty", "choose duty")
			}
		case "Location":
			if sh.Duty == "Off Duty" || x.GPS == nil {
				return problem("gps", "go on duty first")
			}
		case "Check in":
			if !j.ActiveFor(a.User) || sh.Duty == "Off Duty" || !sh.Due.IsZero() || x.Minutes < 1 || x.Minutes > 120 {
				return problem("timer", "accept the job, go on duty and close any current timer first")
			}
		case "Panic", "Backup":
			event = EvCivilAlert
		}
	case "Accept", "Decline", "Attempt", "Note", "Document", "Return", "Signature", "Task":
		if manager || j == nil || j.Assigned != a.User || j.Revision != x.Revision {
			return problem("job", "assignment changed or unavailable")
		}
		switch x.Kind {
		case "Accept", "Decline":
			if j.Status != "Assigned" {
				return problem("job", "job already answered")
			}
		case "Signature":
			if j.Status != "Served" || strings.TrimSpace(x.Note) == "" || len(x.Note) > 150 || slices.ContainsFunc(j.History, func(v CivilAction) bool { return v.Kind == "Signature" }) {
				return problem("job", "sign a completed service")
			}
		default:
			if !j.ActiveFor(a.User) {
				return problem("job", "accept an active job first")
			}
			if x.Kind == "Attempt" && !slices.Contains([]string{"Personally served", "Substitute", "Posted", "No answer", "Vacant", "Evasive", "Wrong address", "Refused", "Moved"}, x.Result) {
				return problem("result", "choose an outcome")
			}
			if x.Kind == "Document" && x.Photo == "" {
				return problem("photo", "attach a document image")
			}
			if strings.TrimSpace(x.Note) == "" {
				return problem("note", "include details")
			}
		}
	default:
		return problem("kind", "unknown activity")
	}
	_, err := e.write(a, event, refs{}, x)
	return err
}

func (s *State) applyCivil(ev ledger.Event) (bool, error) {
	if ev.Type != EvCivil && ev.Type != EvCivilAlert {
		return false, nil
	}
	x, err := decode[CivilAction](ev)
	if err != nil {
		return true, err
	}
	b := &s.Civil
	if b.Jobs == nil {
		b.Jobs = map[string]*CivilJob{}
	}
	if b.Seen == nil {
		b.Seen = map[string]bool{}
	}
	if b.Staff == nil {
		b.Staff = map[string]*CivilShift{}
	}
	b.Seen[ev.Actor+"|"+x.Key] = true
	x.At = ev.At
	x.By = ev.Actor
	sh := b.Staff[x.User]
	if sh == nil && x.Kind != "Intake" {
		sh = &CivilShift{Duty: "Off Duty"}
		b.Staff[x.User] = sh
	}
	j := b.Jobs[x.Job]
	switch x.Kind {
	case "Intake", "Assign":
		if j != nil {
			x.Details.History = j.History
		}
		j = x.Details
		b.Jobs[x.Job] = j
		x.Details = nil
	case "Accept":
		j.Status = "Accepted"
	case "Decline":
		j.Status = "Declined"
	case "Return":
		j.Status = "Returned"
	case "Attempt":
		if slices.Contains([]string{"Personally served", "Substitute", "Posted"}, x.Result) {
			j.Status = "Served"
		}
	case "Note", "Document", "Signature", "Task", "Delivery":
	default:
		if x.GPS != nil && (sh.Duty != "Off Duty" || ev.Type == EvCivilAlert) {
			sh.GPS = x.GPS
		}
		switch x.Kind {
		case "Duty":
			sh.Duty = x.Result
			if sh.Duty == "Off Duty" {
				sh.GPS = nil
			}
		case "Location":
			return true, nil
		case "Check in":
			sh.Due = ev.At.Add(time.Duration(x.Minutes) * time.Minute)
			sh.Job = x.Job
		case "Check out":
			sh.Due = time.Time{}
			sh.Job = ""
		case "Panic", "Backup", "Overdue":
			if sh.Alert != "Panic" {
				sh.Alert = x.Kind
			}
			if x.Kind == "Overdue" {
				sh.Due = time.Time{}
			}
		case "Resolve":
			sh.Alert = ""
		}
		sh.History = append(sh.History, x)
		return true, nil
	}
	j.History = append(j.History, x)
	return true, nil
}

func (e *Engine) QueuePaidCivil(d CivilJob) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if d.IntakeID == "" {
		return "", fmt.Errorf("missing intake")
	}
	for _, j := range e.st.Civil.Jobs {
		if j.IntakeID == d.IntakeID {
			return j.ID, nil
		}
	}
	d.ID = fmt.Sprintf("CS-%05d", len(e.st.Civil.Jobs)+1)
	d.Commission = serviceCommission(d.Fee)
	d.Status = "Unassigned"
	d.Assigned = ""
	d.Revision = 1
	_, err := e.write(SystemActor, EvCivil, refs{}, CivilAction{Kind: "Intake", Key: d.IntakeID, Job: d.ID, Details: &d})
	return d.ID, err
}

// Round the server's two-fifths share to the nearest cent.
func serviceCommission(fee float64) float64 {
	cents := int64(math.Round(fee * 100))
	return float64((cents*2+2)/5) / 100
}
