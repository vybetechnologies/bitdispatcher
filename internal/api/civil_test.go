package api

import (
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"strings"
	"testing"
)

func TestCivilWorkspace(t *testing.T) {
	ts, s, pw := newServer(t)
	s.LAS = true
	s.lasRecordRoutes()
	s.moduleRoutes()
	s.citationRoutes()
	admin := login(t, ts, "admin", pw["admin"])
	const pass = "Civil-testing-20!orange"
	for _, u := range []string{"server1", "server2"} {
		if err := s.Auth.Save(u, u, auth.Process, pass, false); err != nil {
			t.Fatal(err)
		}
	}
	if s.Auth.SetDuties("server1", []string{"process", "field"}) == nil {
		t.Fatal("mixed duties")
	}
	one := login(t, ts, "server1", pass)
	two := login(t, ts, "server2", pass)
	for _, path := range []string{"/api/civil/dispatch", "/api/state", "/api/papers", "/api/civil/manage", "/api/admin/users", "/api/auth/modules", "/api/citations"} {
		if code, _ := one.do("GET", path, nil, true); code != 403 {
			t.Fatal(path, code)
		}
	}
	job := &cad.CivilJob{Assigned: "server1", Caption: "Test caption", Document: "Summons", Deadline: "2030-02-02", Subject: "Test Subject", Home: "100 Test St"}
	assign := cad.CivilAction{Key: "assign01", Kind: "Assign", User: "server1", Details: job}
	const manage = "/api/civil/manage"
	const jobs = "/api/civil/jobs"
	if code, b := admin.do("POST", manage, assign, true); code >= 300 {
		t.Fatal(code, string(b))
	}
	if code, b := two.do("GET", jobs, nil, true); code != 200 || strings.Contains(string(b), "Test Subject") {
		t.Fatal(code, string(b))
	}
	if code, b := admin.do("GET", "/api/civil/dispatch", nil, true); code != 200 || !strings.Contains(string(b), "CS-00001") || strings.Contains(string(b), "Test Subject") {
		t.Fatal(code, string(b))
	}
	act := cad.CivilAction{Kind: "Accept", Key: "accept01", Job: "CS-00001", Revision: 1}
	if code, _ := two.do("POST", jobs, act, true); code < 300 {
		t.Fatal("cross assignment")
	}
	if code, b := one.do("POST", jobs, act, true); code >= 300 {
		t.Fatal(code, string(b))
	}
	act.Kind = "Attempt"
	act.Note = "Try tomorrow"
	act.Key = "attempt1"
	act.Result = "No answer"
	for range 2 {
		if code, b := one.do("POST", jobs, act, true); code >= 300 {
			t.Fatal(code, string(b))
		}
	}
	if code, b := admin.do("POST", "/api/admin/las-records", cad.LASRecord{Kind: "person", Name: "Test Subject", DOB: "1980-03-01", Source: "fixture", Description: "secret"}, true); code != 201 {
		t.Fatal(code, string(b))
	}
	q := map[string]string{"name": "Subject"}
	search := jobs + "/CS-00001/people"
	if code, _ := one.do("POST", search, q, true); code != 400 {
		t.Fatal(code)
	}
	q["purpose"] = "Civil service of process"
	if code, b := one.do("POST", search, q, true); code != 200 || !strings.Contains(string(b), "Test Subject") || strings.Contains(string(b), "secret") {
		t.Fatal(code, string(b))
	}
	assign.Revision = 1
	assign.Job = act.Job
	assign.Key = "assign02"
	assign.User = "server2"
	job.Assigned = "server2"
	if code, b := admin.do("POST", manage, assign, true); code >= 300 {
		t.Fatal(code, string(b))
	}
	if code, _ := one.do("POST", search, q, true); code != 403 {
		t.Fatal(code)
	}
	act.Note = ""
	act.Result = ""
	act.Kind = "Accept"
	act.Key = "accept02"
	act.Revision = 2
	if code, b := two.do("POST", jobs, act, true); code >= 300 {
		t.Fatal(code, string(b))
	}
	if code, b := two.do("POST", jobs, cad.CivilAction{Kind: "Duty", Key: "duty-002", Result: "Serving"}, true); code >= 300 {
		t.Fatal(code, string(b))
	}
	if code, b := two.do("POST", jobs, cad.CivilAction{Kind: "Check in", Job: act.Job, Key: "check-002", Minutes: 10}, true); code >= 300 {
		t.Fatal(code, string(b))
	}
	act.Kind = "Attempt"
	act.Key = "attempt2"
	act.Note = "Delivered"
	act.Result = "Personally served"
	if code, b := two.do("POST", jobs, act, true); code >= 300 {
		t.Fatal(code, string(b))
	}
	if code, _ := two.do("POST", search, q, true); code != 403 {
		t.Fatal(code)
	}
	if _, b := two.do("GET", jobs, nil, true); strings.Count(string(b), "No answer") != 1 || !strings.Contains(string(b), "Served") {
		t.Fatal(string(b))
	}
	act.Kind = "Signature"
	act.Key = "sig-test"
	act.Note = "Fixture Server"
	if code, b := two.do("POST", jobs, act, true); code >= 300 {
		t.Fatal(code, string(b))
	}
	if code, b := two.do("GET", jobs+"/"+act.Job+"/proof", nil, true); code != 200 || !strings.HasPrefix(string(b), "%PDF") {
		t.Fatal(code)
	}
	if code, _ := one.do("GET", jobs+"/"+act.Job+"/proof", nil, true); code != 404 {
		t.Fatal(code)
	}
	if code, b := two.do("POST", jobs, cad.CivilAction{Kind: "Panic", Key: "panic001"}, true); code >= 300 {
		t.Fatal(code, string(b))
	}
	if _, b := admin.do("GET", manage, nil, true); !strings.Contains(string(b), "Panic") {
		t.Fatal(string(b))
	}
}

func TestCivilAdministratorPersonalQueue(t *testing.T) {
	ts, s, pw := newServer(t)
	s.moduleRoutes()
	admin := login(t, ts, "admin", pw["admin"])
	dispatcher := login(t, ts, "d1", pw["d1"])
	const jobs = "/api/civil/jobs"
	const manage = "/api/civil/manage"
	if code, _ := dispatcher.do("GET", jobs, nil, true); code != 403 {
		t.Fatal(code)
	}
	if code, _ := dispatcher.do("POST", "/api/auth/module", map[string]string{"module": "civil"}, true); code != 403 {
		t.Fatal(code)
	}
	if err := s.Auth.Save("server", "Server", auth.Process, auth.GeneratePassword(), false); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"admin", "server"} {
		d := &cad.CivilJob{Assigned: user, Subject: user + " recipient", Caption: "Fixture", Document: "Summons", Deadline: "2030-02-02", Home: "100 Test St"}
		if code, b := admin.do("POST", manage, cad.CivilAction{Kind: "Assign", User: user, Key: "assignment-" + user, Details: d}, true); code >= 300 {
			t.Fatal(code, string(b))
		}
	}
	if code, b := admin.do("GET", jobs, nil, true); code != 200 || strings.Contains(string(b), "server recipient") || !strings.Contains(string(b), "admin recipient") {
		t.Fatal(code, string(b))
	}
	for _, kind := range []string{"Accept", "Attempt"} {
		x := cad.CivilAction{Key: "fixture-" + kind, Kind: kind, Job: "CS-00001", Revision: 1, Note: "Fixture", Result: "No answer"}
		if code, b := admin.do("POST", jobs, x, true); code >= 300 {
			t.Fatal(code, string(b))
		}
	}
	if code, b := admin.do("GET", manage, nil, true); code != 200 || !strings.Contains(string(b), "server recipient") || !strings.Contains(string(b), "No answer") {
		t.Fatal(code, string(b))
	}
	if code, _ := admin.do("GET", "/api/admin/users", nil, true); code != 200 {
		t.Fatal(code)
	}
}
