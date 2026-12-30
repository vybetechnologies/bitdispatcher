package api

import (
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"strings"
	"testing"
	"time"
)

func TestCentralQueue(t *testing.T) {
	j := &cad.Incident{Number: "a", CreatedBy: "Central", Priority: 4, Type: "PATROL", Status: cad.Pending}
	k := &cad.Incident{Number: "b", Priority: 1, Status: cad.Active}
	st := &cad.State{Incidents: map[string]*cad.Incident{"a": j, "b": k}, Units: map[string]*cad.Unit{"x": {Incident: "b"}}}
	if !strings.Contains(centralQueueReply(st, "a"), "waiting for assignment") || !holdRoutineCopy(st, "a") || holdRoutineCopy(st, "b") {
		t.Fatal("queue order")
	}
	j.Status = cad.Active
	j.Units = []cad.Assignment{{Unit: "x"}}
	if centralQueueReply(st, "a") != "" {
		t.Fatal("stale assignment")
	}
	st.Units["x"].Incident = "a"
	if !strings.Contains(centralQueueReply(st, "a"), "was assigned") {
		t.Fatal("assignment")
	}
	j.Units[0].Acked = time.Now()
	if !strings.Contains(centralQueueReply(st, "a"), "acknowledged") {
		t.Fatal("ack")
	}
	j.Units[0].Cleared = time.Now()
	k.Status = cad.Closed
	if centralQueueReply(st, "a") != "" || holdRoutineCopy(st, "a") {
		t.Fatal("clear")
	}
}
func TestCentralPartialVehicle(t *testing.T) {
	a := cad.Vehicle{Model: "Silverado", Color: "White", Plate: "47", PlateCondition: "partial", State: "ND"}
	b := cad.Vehicle{Model: "silverado", Color: "white", Plate: "X47Z", State: "ND"}
	if vehicleSimilarity(a, b) == "" {
		t.Fatal("partial")
	}
	b.State = "MN"
	if vehicleSimilarity(a, b) != "" {
		t.Fatal("state mismatch")
	}
	b.State = "ND"
	b.Model = ""
	if vehicleSimilarity(a, b) != "" {
		t.Fatal("weak match")
	}
}
