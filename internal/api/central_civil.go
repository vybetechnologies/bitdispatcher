package api

import (
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

func (s *Server) processAccounts() map[string]string {
	out := map[string]string{}
	for _, u := range s.Auth.List() {
		if u.Role == auth.Process && !u.Disabled && !u.Demo {
			out[u.Username] = u.Name
		}
	}
	return out
}
func (d *centralDesk) civilOwner(sender string) string {
	if sender == "" {
		return ""
	}
	for user, z := range d.ops.CivilRadios {
		if z == sender {
			return user
		}
	}
	return ""
}
func (d *centralDesk) civilRadioRoutes(s *Server) {
	s.handle("PUT /api/admin/central/civil", auth.Admin, func(w http.ResponseWriter, r *http.Request, _ *auth.Session, a cad.Actor) {
		var in map[string]string
		if !readJSON(w, r, &in) {
			return
		}
		d.Lock()
		defer d.Unlock()
		accounts := s.processAccounts()
		next := map[string]string{}
		used := map[string]bool{}
		for z := range d.config.Accounts {
			used[strings.ToLower(z)] = true
		}
		for user, z := range in {
			z = strings.TrimSpace(z)
			if z == "" {
				continue
			}
			if _, ok := accounts[user]; !ok || used[strings.ToLower(z)] || len(z) > 100 || strings.ContainsAny(z, " \t\n\r") {
				fail(w, 400, "Choose an active process server and a unique Zello login")
				return
			}
			next[user] = z
			used[strings.ToLower(z)] = true
		}
		old := d.ops.CivilRadios
		d.ops.CivilRadios = next
		if d.ops.save(s) != nil {
			d.ops.CivilRadios = old
			fail(w, 500, "Could not save civil radios")
			return
		}
		for _, z := range old {
			delete(d.checks, z)
		}
		slog.Info("Central civil radios saved", "by", a.User, "count", len(next))
		writeJSON(w, 200, next)
	})
}
func (d *centralDesk) civilAnnouncements(s *Server, rows *[]map[string]string) []string {
	senders := []string{}
	valid := s.processAccounts()
	for user, z := range d.ops.CivilRadios {
		if _, ok := valid[user]; !ok || z == "" || d.config.Accounts[z] != "" {
			continue
		}
		senders = append(senders, z)
		if d.config.Mode != "live" {
			continue
		}
		s.Eng.Read(func(st *cad.State) {
			sh := st.Civil.Staff[user]
			if sh == nil || sh.Duty == "Off Duty" || sh.Alert != "" {
				return
			}
			for _, j := range st.Civil.Jobs {
				if j.Status != "Assigned" || j.Assigned != user || len(j.History) == 0 {
					continue
				}
				last := j.History[len(j.History)-1]
				if last.Kind != "Assign" || time.Since(last.At) > 3*time.Minute {
					continue
				}
				*rows = append(*rows, map[string]string{"id": fmt.Sprintf("civil-%s-%d", j.ID, j.Revision), "to": z, "text": "Central. New civil assignment. Review and accept in Civil Service."})
			}
		})
	}
	return senders
}
func (d *centralDesk) civilRadio(s *Server, w http.ResponseWriter, r *http.Request, user, sender, id, code string, q mdtLookupQuery, direct bool) {
	if _, ok := s.processAccounts()[user]; !ok || d.config.Accounts[sender] != "" {
		fail(w, 403, "Radio unavailable")
		return
	}
	reply := func(msg string, pending bool) {
		writeJSON(w, 200, map[string]any{"live": d.config.Mode == "live", "reply": msg, "pendingCheck": pending})
	}
	if d.config.Mode != "live" {
		reply("Simulation only.", false)
		return
	}
	a := cad.Actor{User: user, Role: auth.Process, Duty: auth.DutyProcess, Console: "Central civil radio"}
	duty, job := "Off Duty", ""
	count, waiting := 0, 0
	s.Eng.Read(func(st *cad.State) {
		if sh := st.Civil.Staff[user]; sh != nil {
			duty = sh.Duty
		}
		for _, j := range st.Civil.Jobs {
			if j.ActiveFor(user) {
				job = j.ID
				count++
			}
			if j.Assigned == user && j.Status == "Assigned" {
				waiting++
			}
		}
		if count > 1 {
			if sh := st.Civil.Staff[user]; sh != nil && !sh.Due.IsZero() && st.Civil.Jobs[sh.Job].ActiveFor(user) {
				job = sh.Job
			} else {
				job = ""
			}
		}
	})
	x := cad.CivilAction{Key: "radio-" + id, User: user}
	switch code {
	case "10-02":
		reply("Central. Ten four.", false)
		return
	case "desk-status", "desk-assignment":
		reply(fmt.Sprintf("Central. %s. %d active, %d awaiting acceptance.", duty, count, waiting), false)
		return
	case "10-08":
		x.Kind = "Duty"
		x.Result = "Available"
	case "10-07":
		x.Kind = "Duty"
		x.Result = "Off Duty"
	case "10-97", "10-77":
		if count == 0 {
			reply("Accept a civil job first.", false)
			return
		}
		x.Kind = "Duty"
		x.Result = "Serving"
	case "10-55":
		x.Kind = "Backup"
	case "10-31", "10-57":
		x.Kind = "Panic"
	case "records-cancel":
		delete(d.checks, sender)
		reply("Check cancelled.", false)
		return
	case "records-person", "records-start", "records-confirm", "records-help":
		if job == "" {
			delete(d.checks, sender)
			reply("Select an accepted job in Civil Service for a person check.", false)
			return
		}
		if code == "records-person" || code == "records-help" {
			reply("Civil person check. Full name and birth date, eight digits.", false)
			return
		}
		if d.checks == nil {
			d.checks = map[string]radioCheck{}
		}
		if code == "records-start" {
			delete(d.checks, sender)
			if q.Kind != "person" || checkPrompt(q) == "" {
				reply("Civil person checks only. Verify the name and date of birth.", false)
				return
			}
			d.checks[sender] = radioCheck{q: q, call: job, user: user, direct: direct, expires: time.Now().Add(time.Minute)}
			reply("For service of process on "+job+". "+checkPrompt(q)+". Confirm check or cancel check.", true)
			return
		}
		c := d.checks[sender]
		delete(d.checks, sender)
		if c.user != user || c.call != job || c.direct != direct || time.Now().After(c.expires) || c.q.Kind != "person" {
			reply("Check expired or job changed.", false)
			return
		}
		var hits []map[string]any
		var denied string
		func() {
			d.Unlock()
			defer d.Lock()
			hits, _, denied = s.civilPeople(r, a, user, job, c.q.Name, c.q.DOB, "Civil service of process")
		}()
		if _, valid := s.processAccounts()[user]; !valid || d.civilOwner(sender) != user || d.config.Mode != "live" || denied != "" {
			reply("Check unavailable.", false)
			return
		}
		current := false
		s.Eng.Read(func(st *cad.State) { current = st.Civil.Jobs[job].ActiveFor(user) })
		if !current {
			reply("Job no longer active.", false)
			return
		}
		msg := fmt.Sprintf("Central. %d possible matches. Verify details in Civil Service.", len(hits))
		for _, hit := range hits {
			if flags, ok := hit["safety"].([]string); ok && len(flags) > 0 {
				msg += " Caution. Review safety before contact."
				break
			}
		}
		reply(msg, false)
		return
	default:
		reply("Central. Civil service only. Ten nine.", false)
		return
	}
	if err := s.Eng.Civil(a, x, false); err != nil {
		reply("Not confirmed. Check Civil Service.", false)
		return
	}
	if x.Kind == "Duty" {
		reply("Central. "+x.Result+".", false)
		return
	}
	reply("Central. Civil safety alert recorded. No response confirmed.", false)
}
