package cad

import "testing"

func TestCentralLinkReplay(t *testing.T) {
	path := t.TempDir() + "/ledger.jsonl"
	open := func() *Engine {
		e, err := OpenWithDefaults(path, LASSettings(), LASCallTypes())
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	e := open()
	create := func() string {
		n, err := e.CreateIncident(SystemActor, NewIncident{Type: "PATROL"})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	a, b := create(), create()
	if err := e.SetIncidentLink(SystemActor, a, b, true); err != nil {
		t.Fatal(err)
	}
	e.Close()
	e = open()
	defer e.Close()
	if !e.st.IncidentLinks[a][b] || !e.st.IncidentLinks[b][a] {
		t.Fatal("missing pair")
	}
	if err := e.SetIncidentLink(SystemActor, b, a, false); err != nil || e.st.IncidentLinks[a][b] || e.st.IncidentLinks[b][a] {
		t.Fatal("unlink", err)
	}
}
