package cad

import (
	"testing"
	"time"
)

func TestCentralPhoneReplay(t *testing.T) {
	path := t.TempDir() + "/ledger.jsonl"
	e, err := OpenWithDefaults(path, LASSettings(), LASCallTypes())
	if err != nil {
		t.Fatal(err)
	}
	n, _, err := e.CentralIntake("voice-test", NewIncident{Type: "OTHER", Priority: 3}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	e.Close()
	e, err = OpenWithDefaults(path, LASSettings(), LASCallTypes())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	now := time.Now()
	if e.st.CentralPhoneID(n, now) != "voice-test" || e.st.CentralPhoneID("unrelated", now) != "" || e.st.CentralPhoneID(n, now.Add(90*24*time.Hour)) != "" {
		t.Fatal("phone replay or expiry")
	}
}
