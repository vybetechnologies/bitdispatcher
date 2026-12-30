package api

import (
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCentralCivilRadio(t *testing.T) {
	_, s, _ := newServer(t)
	s.LAS = true
	if err := s.Auth.Save("process1", "Server", auth.Process, auth.GeneratePassword(), false); err != nil {
		t.Fatal(err)
	}
	d := centralDesk{config: centralConfig{Mode: "live"}, ops: centralOps{CivilRadios: map[string]string{"process1": "radio1"}}}
	q := mdtLookupQuery{Kind: "person", Name: "Test Person", DOB: "1985-01-01"}
	send := func(code string) string {
		d.Lock()
		defer d.Unlock()
		w := httptest.NewRecorder()
		d.civilRadio(s, w, httptest.NewRequest("POST", "/", nil), "process1", "radio1", "test-"+code, code, q, false)
		return w.Body.String()
	}
	if !strings.Contains(send("records-start"), "accepted job") || !strings.Contains(send("desk-close"), "Civil service only") {
		t.Fatal("civil restrictions")
	}
	a := cad.Actor{User: "process1", Role: auth.Process}
	job := &cad.CivilJob{Assigned: a.User, Caption: "Test", Subject: "Test Person", Document: "Summons", Deadline: "2031-05-05", Home: "Test location"}
	if err := s.Eng.Civil(cad.SystemActor, cad.CivilAction{Kind: "Assign", Details: job, User: a.User, Key: "assign123"}, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(send("records-start"), "accepted job") {
		t.Fatal("unaccepted job")
	}
	if err := s.Eng.Civil(a, cad.CivilAction{Kind: "Accept", Job: "CS-00001", Revision: 1, Key: "accept123"}, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(send("records-start"), "Confirm check") {
		t.Fatal("active job")
	}
	job.Assigned = "other"
	if err := s.Eng.Civil(cad.SystemActor, cad.CivilAction{Kind: "Assign", Job: "CS-00001", User: "other", Details: job, Revision: 1, Key: "assign456"}, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(send("records-confirm"), "accepted job") {
		t.Fatal("reassigned")
	}
	if !strings.Contains(send("10-57"), "safety alert recorded") {
		t.Fatal("panic unavailable")
	}
}
