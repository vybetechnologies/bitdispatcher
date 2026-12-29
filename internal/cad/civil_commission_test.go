package cad

import "testing"

func TestServiceCommission(t *testing.T) {
	for fee, want := range map[float64]float64{0: 0, 125: 50, 195: 78, 175: 70, 245: 98, 101.99: 40.80, 99.98: 39.99} {
		if got := serviceCommission(fee); got != want {
			t.Errorf("fee %v got %v want %v", fee, got, want)
		}
	}
}

func TestPaidAssignmentCommission(t *testing.T) {
	e, err := Open(t.TempDir() + "/ledger.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	d := CivilJob{IntakeID: "online", Fee: 245, Subject: "Example", Caption: "Fixture", Document: "Summons", Deadline: "2099-01-01", Home: "Test address", Documents: []string{"papers.pdf"}}
	id, err := e.QueuePaidCivil(d)
	if err != nil {
		t.Fatal(err)
	}
	d.Assigned = "server"
	d.Fee = 1
	d.Commission = 500
	d.Documents = nil
	if err = e.Civil(SystemActor, CivilAction{Key: "assign-test", Kind: "Assign", User: d.Assigned, Job: id, Revision: 1, Details: &d}, true); err != nil {
		t.Fatal(err)
	}
	e.Read(func(st *State) {
		j := st.Civil.Jobs[id]
		if j.Fee != 245 || j.Commission != 98 || len(j.Documents) != 1 {
			t.Fatal("paid assignment changed")
		}
	})
}
