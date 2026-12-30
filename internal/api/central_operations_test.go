package api

import (
	"testing"
	"time"
)

func TestCentralSchedule(t *testing.T) {
	start := time.Now().UTC().Truncate(time.Second)
	end := start.Add(time.Hour)
	r := checkRule{Every: 30, Temporary: 5, Until: end.Format(time.RFC3339), Changed: start}
	if !r.due(start, start, start).Equal(start.Add(5*time.Minute)) || !r.due(end, start, start).Equal(end.Add(30*time.Minute)) {
		t.Fatal("temporary schedule")
	}
	if !r.due(start, start.Add(time.Minute), start).Equal(start.Add(6 * time.Minute)) {
		t.Fatal("check reset")
	}
	r.Every = 0
	if !r.due(end, start, start).IsZero() {
		t.Fatal("expired temporary")
	}
}
func TestCentralConsent(t *testing.T) {
	s := &Server{DataDir: t.TempDir()}
	d := centralDesk{ops: centralOps{Requests: map[string]returnCall{}}}
	x := centralCall{origin: "+17015550101", Callback: "701-555-0102", CallbackRequested: true}
	d.callback(s, "one", x)
	if len(d.ops.Requests) != 0 {
		t.Fatal("unmatched caller")
	}
	x.Callback = "(701) 555-0101"
	d.callback(s, "one", x)
	if d.ops.Requests["one"].Phone != x.origin {
		t.Fatal("missing callback")
	}
	d.ops.Requests["one"] = returnCall{Used: true}
	d.callback(s, "one", x)
	if !d.ops.Requests["one"].Used {
		t.Fatal("duplicate")
	}
	for _, p := range []string{"911", "+19005550111", "unknown", "7019111234"} {
		if dutyPhone(p) != "" {
			t.Fatal("invalid number")
		}
	}
}

func TestCentralAttempts(t *testing.T) {
	now := time.Now()
	w := welfareRound{Key: "welfare-A", Next: now}
	for i := 1; i <= 3; i++ {
		key := w.token()
		if w.receipt(key, now.Add(-time.Second)) || !w.receipt(key, now) || w.Sent != i || w.receipt(key, now.Add(time.Minute)) {
			t.Fatal("timing or replay", i)
		}
		now = now.Add(time.Minute)
	}
	if w.receipt(w.token(), now) || !w.Next.Equal(now) {
		t.Fatal("fourth attempt")
	}
}
