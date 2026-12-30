package api

import (
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"github.com/biodream-llc/bitdispatcher/internal/ng911"
	"strings"
	"testing"
	"time"
)

func TestCentralPictureIsolation(t *testing.T) {
	now := time.Now()
	j := &cad.Incident{Number: "A", Priority: 2, Type: "PATROL", Location: &ng911.Location{Address: "123 secret"}, Caller: &cad.Caller{Callback: "5551234"}}
	k := &cad.Incident{Number: "B", Priority: 1, Location: &ng911.Location{Address: "123 SECRET"}, Caller: &cad.Caller{Callback: "5551234"}}
	st := &cad.State{Incidents: map[string]*cad.Incident{"A": j, "B": k}, RadioLog: map[string][]cad.RadioEntry{"A": {{At: now, Summary: "Entry reported", Transcript: "secret", Strain: true}}, "B": {{Summary: "unrelated"}}}}
	p := buildPicture(st, j, now, "")
	if len(p.Board) != 2 || p.Board[0].Number != "B" || len(p.Board[0].Match) != 2 || !strings.Contains(p.Brief, "Entry reported") || len(p.Review) != 1 {
		t.Fatal(p)
	}
	for _, v := range []string{"secret", "5551234", "unrelated"} {
		if strings.Contains(p.Brief, v) {
			t.Fatal(v)
		}
	}
	k.Status = cad.Closed
	if len(buildPicture(st, j, now, "").Board) != 1 {
		t.Fatal("closed call on board")
	}
}

func TestCentralLinkNotices(t *testing.T) {
	now := time.Now()
	j := &cad.Incident{Number: "A", Timeline: []cad.Entry{{Kind: "incident-link", At: now, Seq: 52}}}
	st := &cad.State{IncidentLinks: map[string]map[string]bool{"A": {"B": true}}, Incidents: map[string]*cad.Incident{"B": {Number: "B"}}, RadioLog: map[string][]cad.RadioEntry{"B": {{At: now, ID: "x", Urgent: true, Transcript: "private"}}}}
	rows := linkedNotices(st, j, "officer", now, now)
	if len(rows) != 2 || rows[0]["to"] != "officer" || strings.Contains(rows[1]["text"], "private") {
		t.Fatal(rows)
	}
	if len(linkedNotices(st, j, "officer", now, now.Add(2*time.Minute))) != 0 {
		t.Fatal("stale alert")
	}
}
func TestCentralRehearsal(t *testing.T) {
	a, err := phraseKey("  These ARE sample words ", []byte("test-salt"))
	b, _ := phraseKey("these are sample words", []byte("test-salt"))
	if err != nil || len(a) != 32 || string(a) != string(b) {
		t.Fatal("normalization")
	}
	if _, err := phraseKey("short", nil); err == nil {
		t.Fatal("accepted single word")
	}
}
