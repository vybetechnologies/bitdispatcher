package api

import (
	"bytes"
	"encoding/json"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type checkRule struct {
	User, Phone, Until string
	Every, Temporary   int
	Changed            time.Time
}
type returnCall struct {
	Phone   string
	Expires time.Time
	Used    bool
}
type centralOps struct {
	Rules    map[string]checkRule
	Requests map[string]returnCall
	Last     map[string]time.Time
}

const opsFile = "central-operations.json"

func (o centralOps) save(s *Server) error {
	b, e := json.Marshal(o)
	if e != nil {
		return e
	}
	return writeFileAtomic(s.DataDir, opsFile, b)
}

var phonePattern = regexp.MustCompile("^[2-9][0-9]{2}[2-9][0-9]{6}$")

func dutyPhone(raw string) string {
	v := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(raw)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "+1"), "1")
	if !phonePattern.MatchString(v) || v[1:3] == "11" || v[4:6] == "11" || strings.HasPrefix(v, "900") {
		return ""
	}
	return "+1" + v
}
func (d *centralDesk) callback(s *Server, id string, x centralCall) {
	p := dutyPhone(x.origin)
	if p == "" || p != dutyPhone(x.Callback) || p == os.Getenv("LAS_VAPI_LINE") || d.ops.Requests == nil {
		return
	}
	if _, exists := d.ops.Requests[id]; exists {
		return
	}
	d.ops.Requests[id] = returnCall{p, time.Now().Add(24 * time.Hour), false}
	if d.ops.save(s) != nil {
		delete(d.ops.Requests, id)
		slog.Error("Callback could not be saved")
	}
}
func (r checkRule) due(now, checked, status time.Time) time.Time {
	interval := r.Every
	until, _ := time.Parse(time.RFC3339, r.Until)
	if r.Temporary > 0 && now.Before(until) {
		interval = r.Temporary
	} else if r.Temporary > 0 && until.After(checked) {
		checked = until
	}
	if interval <= 0 {
		return time.Time{}
	}
	if status.After(checked) {
		checked = status
	}
	if r.Changed.After(checked) {
		checked = r.Changed
	}
	return checked.Add(time.Duration(interval) * time.Minute)
}
func (d *centralDesk) welfare(s *Server, m []map[string]string, id, sender, user string, checked, status time.Time) []map[string]string {
	r := d.ops.Rules[id]
	if r.User != user {
		return m
	}
	due := r.due(time.Now(), checked, status)
	if due.IsZero() || time.Now().Before(due) {
		return m
	}
	key := "welfare-" + id + "-" + due.UTC().Format("20060102150405")
	if time.Since(due) < 90*time.Second {
		return append(m, map[string]string{"id": key, "to": sender, "text": centralSpell(id) + ", Central. Status check. Are you okay?"})
	}
	if !d.seen[key] {
		d.seen[key] = true
		go centralNotice(s, "Overdue status check "+id)
	}
	return m
}
func (d *centralDesk) operationRoutes(s *Server) {
	o := &d.ops
	if b, e := os.ReadFile(filepath.Join(s.DataDir, opsFile)); e == nil {
		if json.Unmarshal(b, o) != nil {
			slog.Error("Invalid Central operations file")
			return
		}
	} else if !os.IsNotExist(e) {
		return
	}
	if o.Rules == nil {
		o.Rules = map[string]checkRule{}
	}
	if o.Requests == nil {
		o.Requests = map[string]returnCall{}
	}
	if o.Last == nil {
		o.Last = map[string]time.Time{}
	}
	const path = "/api/admin/central/operations"
	key, line := os.Getenv("LAS_VAPI_KEY"), os.Getenv("LAS_VAPI_PHONE_ID")
	ready := func() bool { return key != "" && line != "" && d.config.Mode == "live" }
	s.handle("GET "+path, auth.Admin, func(w http.ResponseWriter, r *http.Request, _ *auth.Session, _ cad.Actor) {
		d.Lock()
		defer d.Unlock()
		ids := []string{}
		for id, c := range o.Requests {
			if time.Now().Before(c.Expires) && !c.Used {
				ids = append(ids, id)
			}
		}
		writeJSON(w, 200, map[string]any{"Rules": o.Rules, "Callbacks": ids, "Ready": ready()})
	})
	s.handle("PUT "+path, auth.Admin, func(w http.ResponseWriter, r *http.Request, _ *auth.Session, a cad.Actor) {
		var rules map[string]checkRule
		if !readJSON(w, r, &rules) {
			return
		}
		d.Lock()
		defer d.Unlock()
		units := s.centralPatrolUnits()
		next := map[string]checkRule{}
		for id, v := range rules {
			if units[id] == "" || units[id] != v.User {
				continue
			}
			if v.Phone != "" {
				v.Phone = dutyPhone(v.Phone)
				if v.Phone == "" || v.Phone == os.Getenv("LAS_VAPI_LINE") {
					fail(w, 400, "Invalid duty number")
					return
				}
			}
			until, err := time.Parse(time.RFC3339, v.Until)
			if v.Every < 0 || v.Every > 1440 || v.Temporary < 0 || v.Temporary > 1440 || v.Temporary > 0 && err != nil {
				fail(w, 400, "Use 0-1440 minutes and an end time for temporary checks")
				return
			}
			if v.Temporary == 0 || time.Now().After(until) {
				v.Until = ""
				v.Temporary = 0
			}
			old := o.Rules[id]
			v.Changed = old.Changed
			if old != v {
				v.Changed = time.Now()
			}
			next[id] = v
		}
		old := o.Rules
		o.Rules = next
		if o.save(s) != nil {
			o.Rules = old
			fail(w, 500, "Save failed")
			return
		}
		slog.Info("Central schedules updated", "by", a.User)
		writeJSON(w, 200, true)
	})
	s.handle("POST "+path, auth.Admin, func(w http.ResponseWriter, r *http.Request, _ *auth.Session, a cad.Actor) {
		var x struct{ Unit, Callback string }
		if !readJSON(w, r, &x) {
			return
		}
		d.Lock()
		if !ready() || (x.Unit == "") == (x.Callback == "") {
			d.Unlock()
			fail(w, 400, "Select one eligible destination in live mode")
			return
		}
		phone := ""
		greeting := "Central Dispatch, automated Lakes Area Security dispatcher returning a requested call. Is this a good time?"
		c := o.Requests[x.Callback]
		if x.Unit != "" {
			v := o.Rules[x.Unit]
			if v.User != "" && s.centralPatrolUnits()[x.Unit] == v.User {
				s.Eng.Read(func(st *cad.State) {
					if u := st.Units[x.Unit]; u != nil && u.Status != cad.OutOfService {
						phone = v.Phone
					}
				})
			}
			greeting = "Central Dispatch, automated Lakes Area Security dispatcher. Is it safe to speak? Please report your status on LAS Dispatch."
		} else if !c.Used && time.Now().Before(c.Expires) {
			phone = c.Phone
		}
		if phone == "" || dutyPhone(phone) != phone || phone == os.Getenv("LAS_VAPI_LINE") || time.Since(o.Last[phone]) < time.Minute {
			d.Unlock()
			fail(w, 409, "Off duty, unavailable, expired or recently called")
			return
		}
		o.Last[phone] = time.Now()
		if x.Callback != "" {
			c.Used = true
			o.Requests[x.Callback] = c
		}
		err := o.save(s)
		d.Unlock()
		if err != nil {
			fail(w, 500, "Cannot reserve call")
			return
		}
		payload, _ := json.Marshal(map[string]any{"phoneNumberId": line, "assistantId": "c4bae778-0c77-4474-ace3-01e508be34bc", "customer": map[string]string{"number": phone}, "assistantOverrides": map[string]string{"firstMessage": greeting}})
		req, _ := http.NewRequest("POST", "https://api.vapi.ai/call", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "LAS-CAD/1.0")
		resp, err := (&http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
		if resp != nil {
			defer resp.Body.Close()
		}
		slog.Info("Central outbound attempt", "by", a.User, "unit", x.Unit, "request", x.Callback)
		if err != nil || resp.StatusCode/100 != 2 {
			if err == nil && resp.StatusCode/100 == 4 && x.Callback != "" {
				d.Lock()
				c.Used = false
				o.Requests[x.Callback] = c
				o.save(s)
				d.Unlock()
			}
			fail(w, 502, "Call not confirmed. Verify in Vapi before retrying.")
			return
		}
		writeJSON(w, 200, true)
	})
}
