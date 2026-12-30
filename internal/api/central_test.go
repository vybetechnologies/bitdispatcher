package api

import (
	"bytes"
	"encoding/json"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCentralRouting(t *testing.T) {
	var codes map[string]string
	if json.Unmarshal(centralBook, &codes) != nil || len(codes) != 97 || codes["10-77"] != "Enroute" || codes["10-97"] != "Arrived at Scene" || codes["10-93"] != "" {
		t.Fatal("codebook")
	}
	if centralSpell("12-A-1901") != "one two Alpha one nine zero one" {
		t.Fatal("radio alphabet")
	}
	_, s, _ := newServer(t)
	s.DataDir = t.TempDir()
	t.Setenv("LAS_CENTRAL_VAPI", strings.Repeat("V", 32))
	t.Setenv("LAS_CENTRAL_RADIO", strings.Repeat("R", 32))
	if err := os.WriteFile(filepath.Join(s.DataDir, "central.json"), []byte(`{"Mode":"live","Channel":"LAS"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s.centralRoutes()
	post := func(path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/central/"+path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+strings.Repeat(token, 32))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w
	}
	body := `{"message":{"call":{"id":"fixture"},"toolCallList":[{"id":"tool","function":{"name":"submit_call","arguments":{"address":"Test","summary":"Gun reported","safe":true,"confirmed":true,"kind":"patrol"}}}]}}`
	if post("vapi", "R", body).Code != 403 {
		t.Fatal("radio key on phone")
	}
	for range 2 {
		w := post("vapi", "V", body)
		if !strings.Contains(w.Body.String(), "911") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	s.Eng.Read(func(st *cad.State) {
		if len(st.Incidents) != 1 {
			t.Fatal("duplicate")
		}
		for _, j := range st.Incidents {
			if j.Priority != 1 || len(j.Units) != 0 {
				t.Fatal("urgent call")
			}
		}
	})
	for _, kind := range []string{"officer", "supervisor", "report", "information"} {
		msg := strings.NewReplacer("fixture", kind, "Gun reported", "Please return my call", "patrol", kind, "Test", "").Replace(body)
		w := post("vapi", "V", msg)
		if !strings.Contains(w.Body.String(), "Message logged") {
			t.Fatal(kind, w.Body.String())
		}
	}
	s.Eng.Read(func(st *cad.State) {
		count := 0
		for _, j := range st.Incidents {
			if j.Priority == 5 {
				count++
				if len(j.Units) != 0 || j.Location != nil || j.Type != "OTHER" {
					t.Fatal("message treated as dispatch")
				}
			}
		}
		if count != 4 {
			t.Fatal(count)
		}
	})
	x, _ := json.Marshal(map[string]any{"Sender": "unknown", "Channel": "LAS", "Code": "10-08", "ID": "msg", "At": time.Now().Unix()})
	if post("radio", "R", string(x)).Code != 403 {
		t.Fatal("unmapped")
	}
}

func TestCentralCheck(t *testing.T) {
	ts, s, _ := newServer(t)
	s.LAS = true
	pw := auth.GeneratePassword()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.Auth.Save("officer", "Officer", auth.Field, pw, false))
	must(s.Eng.SaveUnit(cad.SystemActor, cad.UnitDef{ID: "SEC1", Type: "patrol", Agency: "LAS"}))
	must(s.Auth.SetMDTUnit("officer", "SEC1"))
	n, err := s.Eng.CreateIncident(cad.SystemActor, cad.NewIncident{Type: "OTHER"})
	must(err)
	_, err = s.Eng.SaveVehicle(cad.SystemActor, n, cad.Vehicle{Plate: "ZYX987", State: "ND", Role: "involved", Owner: "PRIVATE OWNER"})
	must(err)
	d := centralDesk{config: centralConfig{Mode: "live", Accounts: map[string]string{"radio": "officer"}}, seen: map[string]bool{}}
	d.recordRoute(s)
	if s.centralPatrolUnits()["SEC1"] != "officer" {
		t.Fatal("patrol mapping")
	}
	q := mdtLookupQuery{Kind: "vehicle", Plate: "ZYX987", State: "ND"}
	run := func(code, id string) string { return d.records(s, "radio", "SEC1", "records-"+code, q, id, false) }
	if !strings.Contains(run("start", "1"), "requires an active call") {
		t.Fatal("unassigned")
	}
	must(s.Auth.SetDuties("officer", []string{auth.DutyAdmin, auth.DutyField}))
	if msg := run("start", "admin1"); !strings.Contains(msg, "Zulu") {
		t.Fatal(msg)
	}
	if msg := run("confirm", "admin2"); !strings.Contains(msg, "Possible LAS match") {
		t.Fatal(msg)
	}
	saved := d.checks["radio"]
	if saved.call != "" || saved.q.Purpose != "admin-unassigned" {
		t.Fatal("wrong audit purpose")
	}
	if hits, ok := s.radioHits(saved, cad.Actor{User: "officer", Role: auth.Field, Duty: auth.DutyField}); !ok || len(hits) != 1 {
		t.Fatal("admin MDT reload")
	}
	run("start", "admin3")
	must(s.Auth.SetDuties("officer", []string{auth.DutyField}))
	if msg := run("confirm", "admin4"); !strings.Contains(msg, "requires an active call") {
		t.Fatal(msg)
	}
	if _, ok := s.radioHits(saved, cad.Actor{User: "officer", Role: auth.Admin}); ok {
		t.Fatal("revoked admin access")
	}
	must(s.Eng.Dispatch(cad.SystemActor, n, []string{"SEC1"}, nil))
	if msg := d.dispatchRequest(s, "radio", "SEC1", "status", "desk-status", ""); !strings.Contains(msg, "CAD status") {
		t.Fatal(msg)
	}
	if msg := d.dispatchRequest(s, "radio", "SEC1", "assign", "desk-assignment", ""); !strings.Contains(msg, "Priority") {
		t.Fatal(msg)
	}
	if msg := d.dispatchRequest(s, "radio", "SEC1", "note", "desk-note", "gate secure"); !strings.Contains(msg, "confirm update") {
		t.Fatal(msg)
	}
	if msg := d.dispatchRequest(s, "radio", "SEC1", "picture", "desk-picture", ""); !strings.Contains(msg, "Priority") {
		t.Fatal(msg)
	}
	if msg := d.dispatchRequest(s, "radio", "SEC1", "yes", "desk-confirm", ""); !strings.Contains(msg, "Note saved") {
		t.Fatal(msg)
	}
	if msg := d.dispatchRequest(s, "radio", "SEC1", "again", "desk-confirm", ""); !strings.Contains(msg, "No change") {
		t.Fatal(msg)
	}
	if msg := run("start", "2"); !strings.Contains(msg, "Zulu") {
		t.Fatal(msg)
	}
	if msg := d.records(s, "radio", "SEC1", "records-confirm", q, "cross", true); !strings.Contains(msg, "unavailable") {
		t.Fatal("cross-conversation confirmation")
	}
	if msg := run("start", "retry"); !strings.Contains(msg, "Zulu") {
		t.Fatal(msg)
	}
	field := login(t, ts, "officer", pw)
	load := func() (int, []byte) { return field.do("POST", "/api/mdt/central-check", map[string]any{}, true) }
	if code, _ := load(); code != 404 {
		t.Fatal(code)
	}
	if msg := run("confirm", "3"); !strings.Contains(msg, "Possible LAS match") || strings.Contains(msg, "PRIVATE") {
		t.Fatal(msg)
	}
	if code, body := load(); code != 200 || !strings.Contains(string(body), "ZYX987") {
		t.Fatal(code, string(body))
	}
	if msg := run("confirm", "3"); !strings.Contains(msg, "unavailable") {
		t.Fatal("replay")
	}
	_, err = s.Eng.SavePerson(cad.SystemActor, n, cad.Person{Name: "Doe, Jane", First: "Jane", Last: "Doe", DOB: "1980-02-03", Role: "subject"})
	must(err)
	q = mdtLookupQuery{Kind: "person", Name: "Jane Doe", DOB: "1980-02-03"}
	if msg := run("person", "4"); !strings.Contains(msg, "eight digits") {
		t.Fatal(msg)
	}
	if msg := run("start", "5"); !strings.Contains(msg, "Jane Doe") {
		t.Fatal(msg)
	}
	if msg := run("help", "retry-confirm"); !strings.Contains(msg, "pending") {
		t.Fatal(msg)
	}
	if msg := run("confirm", "6"); !strings.Contains(msg, "Possible LAS match") {
		t.Fatal(msg)
	}
}

func TestCentralArea(t *testing.T) {
	for address, allowed := range map[string]bool{"100 Main St, Fargo, ND 58103": true, "101 Main St, Moorhead, MN 56560": true, "100 Main St, Fargo, MN 56560": false, "Fargo, ND 58103": false, "100 Main St, Minneapolis, MN 55401": false} {
		if centralServiceAddress(address) != allowed {
			t.Fatal(address)
		}
	}
}

func TestCentralWarrantSummary(t *testing.T) {
	p := &cad.Person{AgencyEmployee: true, SSN: "PRIVATE", Cautions: []cad.RecordCaution{{Type: "Weapons", Note: "PRIVATE"}}, Warrants: []cad.PersonWarrant{{Status: "active"}, {Status: "recalled"}, {Status: "active", Expires: "2001-01-01"}}}
	hits := []mdtLookupHit{{Person: p, Flags: []*cad.Flag{{Title: "Dogs", Warning: "PRIVATE"}}}}
	summary := radioSummary(hits, true, time.Now())
	for _, word := range []string{"active, 1", "LAS employee", "Dogs", "Weapons", "B O L O"} {
		if !strings.Contains(summary, word) {
			t.Fatal(summary)
		}
	}
	if strings.Contains(summary, "PRIVATE") {
		t.Fatal("private details spoken")
	}
	p.Warrants = p.Warrants[1:]
	if strings.Contains(radioSummary(hits, false, time.Now()), "marked active") {
		t.Fatal("stale warrant")
	}
}
func TestCentralSupervisorRoster(t *testing.T) {
	_, s, _ := newServer(t)
	s.LAS = true
	s.Eng.Read(func(st *cad.State) { st.Settings.UnitTypes = cad.LASSettings().UnitTypes })
	for _, id := range []string{"12-A-1901", "12-A-1902"} {
		if s.Auth.Save(id, id, auth.Admin, auth.GeneratePassword(), false) != nil || s.Auth.SetDuties(id, []string{auth.DutyAdmin, auth.DutySupervisor, auth.DutyField}) != nil || s.Eng.SaveUnit(cad.SystemActor, cad.UnitDef{ID: id, Type: "security-supervisor", Agency: "LAS"}) != nil || s.Auth.SetMDTUnit(id, id) != nil {
			t.Fatal("fixture")
		}
		if !strings.EqualFold(s.centralDutyUnits()[id], id) || s.centralPatrolUnits()[id] != "" {
			t.Fatal("supervisor duty eligibility", id)
		}
	}
}
func TestCentralScreen(t *testing.T) {
	_, s, _ := newServer(t)
	s.LAS = true
	s.Eng.Read(func(st *cad.State) { st.Settings.UnitTypes = cad.LASSettings().UnitTypes })
	s.DataDir = t.TempDir()
	if s.Auth.Save("alice", "Alice Smith", auth.Field, auth.GeneratePassword(), false) != nil || s.Eng.SaveUnit(cad.SystemActor, cad.UnitDef{ID: "SEC1", Type: "security-supervisor", Agency: "LAS"}) != nil || s.Auth.SetMDTUnit("alice", "SEC1") != nil {
		t.Fatal("fixture")
	}
	d := centralDesk{config: centralConfig{Mode: "live"}, seen: map[string]bool{}, ops: centralOps{Rules: map[string]checkRule{"SEC1": {User: "alice", Phone: "+17015550101"}}, Last: map[string]time.Time{}}}
	x := screenRequest{Recipient: "Alice Smith", Expires: time.Now().Add(time.Minute)}
	const caller = "+17015550102"
	s.Eng.Read(func(st *cad.State) { st.Units["SEC1"].Status = cad.OutOfService })
	if d.screenNumber(s, x, caller) != "" {
		t.Fatal("off duty")
	}
	s.Eng.Read(func(st *cad.State) { st.Units["SEC1"].Status = cad.Available })
	if d.screenNumber(s, x, caller) == "" {
		t.Fatal("available")
	}
	x.Supervisor = true
	if d.screenNumber(s, x, caller) != "" {
		t.Fatal("not supervisor")
	}
	x.Supervisor = false
	d.screens = map[string]screenRequest{"test": x}
	dest := d.screenDestination(s, "test", caller)
	screening := dest["destination"].(map[string]any)["transferPlan"].(map[string]any)
	assistant := screening["transferAssistant"].(map[string]any)
	if assistant["silenceTimeoutSeconds"] != 30 || assistant["maxDurationSeconds"] != 90 || assistant["assistantHooksInheritEnabled"] != false || screening["fallbackPlan"].(map[string]any)["endCallEnabled"] != false {
		t.Fatal("screening wait and return policy")
	}
	data, _ := json.Marshal(dest)
	if !strings.Contains(string(data), "warm-transfer-experimental") || d.screenDestination(s, "test", caller)["error"] == nil {
		t.Fatal("screening")
	}
}

func TestCentralPanicPages(t *testing.T) {
	now := time.Now()
	em := &cad.Emergency{Key: "fixture", Unit: "A", Raised: now}
	st := &cad.State{Emergencies: map[string]*cad.Emergency{"fixture": em}, Units: map[string]*cad.Unit{"A": {Status: cad.Available, Emergency: "fixture"}, "B": {Status: cad.Available}, "C": {Status: cad.OutOfService}}}
	radios := map[string]string{"one": "A", "two": "B", "three": "C"}
	for _, source := range []string{"mobile terminal", "Central · Zello"} {
		em.ChannelName = source
		pages := centralPanicPages(st, radios, now)
		if len(pages) != 1 || pages[0]["to"] != "two" || !strings.Contains(pages[0]["text"], "Officer emergency") {
			t.Fatal(pages)
		}
		if centralPanicPages(st, radios, now.Add(time.Minute))[0]["id"] == pages[0]["id"] {
			t.Fatal("missing reminder")
		}
	}
	em.AckedAt = now
	if len(centralPanicPages(st, radios, now)) != 0 {
		t.Fatal("acknowledged")
	}
}
func TestCentralHold(t *testing.T) {
	w := httptest.NewRecorder()
	centralHold(w, httptest.NewRequest("GET", "/api/central/hold.wav", nil))
	b := w.Body.Bytes()
	if w.Code != 200 || len(b) != 32044 || string(b[:4]) != "RIFF" || !bytes.Equal(b[44:], make([]byte, 32000)) {
		t.Fatal("hold audio")
	}
}

func TestCentralWelfareSequence(t *testing.T) {
	_, s, _ := newServer(t)
	s.DataDir = t.TempDir()
	if err := s.Auth.Save("field1", "Field", auth.Field, auth.GeneratePassword(), false); err != nil {
		t.Fatal(err)
	}
	if err := s.Eng.SaveUnit(cad.SystemActor, cad.UnitDef{ID: "SEC1", Type: "patrol", Agency: "LAS"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Auth.SetMDTUnit("field1", "SEC1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Eng.CentralRadio("on", "SEC1", "10-08", ""); err != nil {
		t.Fatal(err)
	}
	d := centralDesk{seen: map[string]bool{}, config: centralConfig{Mode: "live", Accounts: map[string]string{"radio1": "field1"}}, ops: centralOps{Rules: map[string]checkRule{"SEC1": {User: "field1", Every: 1}}}}
	radios := map[string]string{"radio1": "SEC1"}
	now := time.Now().Add(time.Minute * 2)
	for i := 0; i < 3; i++ {
		rows := d.welfare(s, radios, "", now)
		if len(rows) != 1 || rows[0]["to"] != "radio1" {
			t.Fatal(i, rows)
		}
		if len(d.welfare(s, radios, rows[0]["id"], now)) != 0 {
			t.Fatal("duplicate check")
		}
		now = now.Add(time.Minute)
		if len(d.welfare(s, radios, "", now.Add(-time.Millisecond))) != 0 {
			t.Fatal("early retry")
		}
	}
	s.Eng.Read(func(st *cad.State) {
		if len(st.Emergencies) > 0 {
			t.Fatal("early panic")
		}
	})
	d.welfare(s, radios, "", now)
	d.welfare(s, radios, "", now)
	s.Eng.Read(func(st *cad.State) {
		pages := centralPanicPages(st, radios, time.Now())
		if len(st.Emergencies) != 1 || len(pages) != 1 || pages[0]["to"] != "channel" || !strings.HasPrefix(pages[0]["id"], "priority-one-welfare-") {
			t.Fatal("missing priority one", pages)
		}
	})
}
