package cad

import (
	"path/filepath"
	"testing"
	"time"
)

func TestCivilTimerReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "civil.jsonl")
	e, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	e.now = func() time.Time { return now }
	server := Actor{User: "fixture", Role: "process", Duty: "process"}
	write := func(x CivilAction, manager bool) {
		t.Helper()
		a := server
		if manager {
			a = SystemActor
		}
		if err := e.Civil(a, x, manager); err != nil {
			t.Fatal(err)
		}
	}
	write(CivilAction{Key: "fixture-assignment", Kind: "Assign", User: server.User, Details: &CivilJob{Assigned: server.User, Subject: "Sample recipient", Caption: "Sample", Document: "Notice", Deadline: "2030-01-01", Home: "Example"}}, true)
	const job = "CS-00001"
	write(CivilAction{Key: "fixture-accept", Kind: "Accept", Job: job, Revision: 1}, false)
	write(CivilAction{Key: "fixture-duty", Kind: "Duty", Result: "Serving"}, false)
	write(CivilAction{Key: "fixture-check", Kind: "Check in", Job: job, Minutes: 5}, false)
	alarm := CivilAction{Key: "fixture-alarm", Kind: "Overdue", User: server.User, Job: job}
	write(alarm, true)
	if e.st.Civil.Staff[server.User].Alert != "" {
		t.Fatal("early alert")
	}
	now = now.Add(6 * time.Minute)
	write(alarm, true)
	if err = e.Close(); err != nil {
		t.Fatal(err)
	}
	e, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	write(alarm, true)
	sh := e.st.Civil.Staff[server.User]
	if sh.Alert != "Overdue" || !sh.Due.IsZero() || len(sh.History) != 3 || !e.st.Civil.Jobs[job].ActiveFor(server.User) {
		t.Fatal("incorrect replay")
	}
	if len(e.st.Papers) != 0 || len(e.st.Incidents) != 0 {
		t.Fatal("civil job leaked to patrol")
	}
}
