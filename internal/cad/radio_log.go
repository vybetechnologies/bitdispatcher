package cad

import (
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/ledger"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
)

type RadioEntry struct {
	ID, Unit, Officer, Transcript, Summary, Source, Correction string
	At                                                         time.Time
	Confidence                                                 float64
	Tags                                                       []string
	Audio, Strain                                              bool
	Urgent                                                     bool
}

var radioRules = []struct {
	tag, summary string
	re           *regexp.Regexp
}{
	{"on scene", "Arrived on scene", regexp.MustCompile(`\b(on scene|on location|arrived at (the )?(site|scene|address)|ten ninety seven|10 97)\b`)},
	{"contact", "Contact reported", regexp.MustCompile(`\b(making contact|made contact|contacted|speaking (with|to))\b`)},
	{"entry", "Entry reported", regexp.MustCompile(`\b(making (an )?entry|entering|going (in|inside)|made entry|going through the door)\b`)},
	{"detention", "Detention reported", regexp.MustCompile(`\b(detained|detaining|in custody)\b`)},
	{"medical", "Medical update", regexp.MustCompile(`\b(medical|ambulance|injury|injured|bleeding|ems|e m s|first aid)\b`)},
	{"all clear", "All clear reported", regexp.MustCompile(`\b(all clear|building is secure|scene is secure)\b`)},
	{"cleared", "Unit cleared", regexp.MustCompile(`\b(clear of (the )?(call|scene)|cleared (from )?(the )?(call|scene)|clear and available|back in service|^cleared)$`)},
}
var radioNormalize = regexp.MustCompile("[^a-z0-9]+")
var negativeRadio = regexp.MustCompile(`\b(no|not|never|negative|without|isn t|hasn t|haven t|don t|didn t|false|cancel|disregard|testing|test|drill|simulation)\b`)
var radioDanger = regexp.MustCompile(`\b(shots?|gunfire|weapons?|armed subject|officer down|mayday|may day|need (a |immediate )?backup|need back up|requesting back ?up|send back ?up|panic)\b`)
var correction = regexp.MustCompile(`\b(correction|correct my last|amend my last)\b`)

func (r *RadioEntry) classify() {
	text := strings.TrimSpace(radioNormalize.ReplaceAllString(strings.ToLower(r.Transcript), " "))
	var summaries []string
	if correction.MatchString(text) && !radioDanger.MatchString(text) {
		r.Tags = []string{"correction"}
		r.Summary = "Correction to previous transmission"
		return
	}
	for _, part := range regexp.MustCompile(`[,.;!?]|\b(?:but|however)\b`).Split(strings.ToLower(r.Transcript), -1) {
		clause := strings.TrimSpace(radioNormalize.ReplaceAllString(part, " "))
		if negativeRadio.MatchString(clause) && !radioDanger.MatchString(negativeRadio.Split(clause, 2)[0]) {
			continue
		}
		if radioDanger.MatchString(clause) && !r.Urgent {
			r.Urgent = true
			r.Tags = append(r.Tags, "emergency")
			summaries = append(summaries, "Urgent radio traffic")
		}
		for _, rule := range radioRules {
			if rule.re.MatchString(clause) && !slices.Contains(r.Tags, rule.tag) {
				r.Tags = append(r.Tags, rule.tag)
				summaries = append(summaries, rule.summary)
			}
		}
	}
	if len(r.Tags) == 0 {
		r.Tags = []string{"update"}
		summaries = []string{"Field update"}
	}
	if text == "" {
		summaries = []string{"Unintelligible transmission. Review audio"}
	}
	for _, detail := range []string{"front door", "rear door", "east door", "west door", "east side", "west side", "north side", "south side", "open door", "securing the building"} {
		if strings.Contains(text, detail) {
			summaries = append(summaries, detail)
		}
	}
	r.Summary = strings.Join(summaries, ", ")
}

func (s *State) EntryWatch(id string) time.Time {
	u := s.Units[id]
	if u == nil || u.Incident == "" {
		return time.Time{}
	}
	var start, last time.Time
	if j := s.Incidents[u.Incident]; j != nil {
		for _, a := range j.Units {
			if a.Unit == id && a.Cleared.IsZero() {
				start = a.Dispatched
			}
		}
	}
	for _, r := range s.RadioLog[u.Incident] {
		if r.Unit != id || r.At.Before(start) || r.Transcript == "" {
			continue
		}
		if slices.Contains(r.Tags, "entry") || !last.IsZero() {
			last = r.At
		}
		if slices.Contains(r.Tags, "all clear") && r.Confidence >= .75 && !r.Urgent {
			last = time.Time{}
		}
	}
	return last
}

func (e *Engine) LogRadio(number string, r RadioEntry) (RadioEntry, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	u := e.st.Units[r.Unit]
	j := e.st.Incidents[number]
	for _, prev := range e.st.RadioLog[number] {
		if prev.ID == r.ID {
			return prev, nil
		}
	}
	if u == nil || j == nil || u.Incident != number || j.Status == Closed {
		return RadioEntry{}, fmt.Errorf("assignment changed")
	}
	assigned := false
	for _, a := range j.Units {
		if a.Unit == r.Unit && a.Cleared.IsZero() && !r.At.Before(a.Dispatched) {
			assigned = true
		}
	}
	if !assigned {
		return RadioEntry{}, fmt.Errorf("not assigned at transmission")
	}
	r.classify()
	if r.Strain {
		r.Tags = append(r.Tags, "pace and volume cue")
	}
	if slices.Contains(r.Tags, "correction") {
		for _, prev := range e.st.RadioLog[number] {
			if prev.Officer == r.Officer && prev.Unit == r.Unit && !prev.At.After(r.At) {
				r.Correction = prev.ID
			}
		}
		if r.Correction == "" {
			r.Summary = "Correction without prior transmission"
		}
	}
	actor := centralActor(r.ID)
	text := fmt.Sprintf("%s [%s] %s — %s", r.Unit, strings.Join(r.Tags, ", "), r.Summary, r.Transcript)
	if _, err := e.write(actor, EvIncNote, refs{Unit: r.Unit, Incident: number}, noteData{Text: text, Priority: r.Urgent, Radio: &r}); err != nil {
		return RadioEntry{}, err
	}
	if r.Urgent {
		if u.Emergency == "" {
			em := Emergency{Key: ledger.NewID(), Unit: r.Unit, Alias: r.Unit, ChannelName: "Central radio distress", Raised: e.now()}
			_, err := e.write(centralActor(r.ID+"-panic"), EvEmergency, refs{Unit: r.Unit, Incident: number}, em)
			return r, err
		}
		return r, nil
	}
	if r.Confidence >= .75 && u.Emergency == "" && !r.At.Before(u.StatusAt) {
		next, inc := "", number
		if slices.Contains(r.Tags, "on scene") && (u.Status == Dispatched || u.Status == Enroute) {
			next = OnScene
		}
		if slices.Contains(r.Tags, "cleared") && !slices.Contains(r.Tags, "all clear") && e.st.EntryWatch(r.Unit).IsZero() && (u.Status == OnScene || u.Status == Enroute || u.Status == Dispatched) {
			next = Available
			inc = ""
		}
		if next != "" {
			_, err := e.write(centralActor(r.ID+"-status"), EvUnitStatus, refs{Incident: number, Unit: r.Unit}, statusData{Status: next, Prev: u.Status, PrevIncident: number, Incident: inc, Reason: "Officer radio update"})
			return r, err
		}
	}
	return r, nil
}

func (e *Engine) draftRadio(number, unit string) {
	rows := e.st.RadioLog[number]
	author := ""
	for _, r := range rows {
		if r.Unit == unit {
			author = r.Officer
		}
	}
	if author == "" {
		return
	}
	for _, report := range e.st.Reports {
		if report.Incident == number && report.Author == author {
			return
		}
	}
	var b strings.Builder
	b.WriteString("Radio timeline draft. Verify the transcript, corrections and facts before submission.\n")
	for i, r := range rows {
		if b.Len()+len(r.Transcript) > 98000 {
			b.WriteString("\nAdditional entries in CAD radio log.")
			break
		}
		ref := ""
		if r.Correction != "" {
			for k, p := range rows {
				if p.ID == r.Correction {
					ref = fmt.Sprintf(" (amends #%d)", k+1)
				}
			}
		}
		fmt.Fprintf(&b, "\n#%d %s %s%s: %s\n", i+1, r.At.Format(time.RFC3339), r.Unit, ref, r.Transcript)
	}
	if _, err := e.saveReportLocked(Actor{User: author, Role: "field", Duty: DutyField, Console: "Central automatic draft"}, RMSReport{Incident: number, Narrative: b.String()}); err != nil {
		slog.Error("Radio draft failed", "incident", number, "error", err)
	}
}
