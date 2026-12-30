package cad

import (
	"fmt"
	"testing"
	"time"
)

func TestRadioTimeline(t *testing.T) {
	e, err := OpenWithDefaults(t.TempDir()+"/ledger.jsonl", LASSettings(), LASCallTypes())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	id := "12-A-1901"
	if err = e.SaveUnit(SystemActor, UnitDef{ID: id, Type: "patrol"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"10-08", "10-91"} {
		if _, err = e.CentralRadio(c, id, c, "Test location"); err != nil {
			t.Fatal(err)
		}
	}
	n := e.st.Units[id].Incident
	for i, words := range []string{"unit two on scene", "making entry west door", "correction east door not west", "no weapons", "all clear securing the building", "clear of the scene"} {
		v, err := e.LogRadio(n, RadioEntry{At: time.Now(), Officer: "test", Unit: id, ID: fmt.Sprint(i), Confidence: .99, Transcript: words})
		if err != nil || v.Urgent || i == 2 && v.Correction != "1" || i >= 1 && i <= 3 && e.st.EntryWatch(id).IsZero() || i == 4 && !e.st.EntryWatch(id).IsZero() {
			t.Fatal(i, v, err)
		}
	}
	if len(e.st.Reports) != 1 || e.st.Units[id].Incident != "" {
		t.Fatal("draft/clear", len(e.st.Reports))
	}
}
