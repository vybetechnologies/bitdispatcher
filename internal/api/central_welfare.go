package api

import (
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"log/slog"
	"time"
)

type welfareRound struct {
	User, Sender, Key             string
	Checked, Status, Anchor, Next time.Time
	Sent                          int
}

func (w welfareRound) token() string { return fmt.Sprintf("%s-%d", w.Key, w.Sent+1) }
func (w *welfareRound) receipt(token string, now time.Time) bool {
	if w.Sent >= 3 || token != w.token() || now.Before(w.Next) {
		return false
	}
	w.Sent++
	w.Next = now.Add(time.Minute)
	return true
}
func (d *centralDesk) welfare(s *Server, radios map[string]string, receipt string, now time.Time) []map[string]string {
	o := &d.ops
	if o.Rounds == nil {
		o.Rounds = map[string]welfareRound{}
	}
	var rows []map[string]string
	for sender, id := range radios {
		r := o.Rules[id]
		if r.User == "" {
			r.User = d.config.Accounts[sender]
		}
		if r.User != d.config.Accounts[sender] {
			continue
		}
		var checked, status, anchor time.Time
		active := false
		s.Eng.Read(func(st *cad.State) {
			if u := st.Units[id]; u != nil && u.Status != cad.OutOfService && u.Emergency == "" {
				checked, status = u.Checked, u.StatusAt
				anchor = status
				for _, em := range st.Emergencies {
					if em.Unit == id && em.AckedAt.After(anchor) {
						anchor = em.AckedAt
					}
				}
				if last := st.EntryWatch(id); !last.IsZero() {
					r = entryRule(r.User, last)
				}
				active = true
			}
		})
		if !active {
			continue
		}
		due := r.due(now, checked, anchor)
		if due.IsZero() || now.Before(due) {
			continue
		}
		key := fmt.Sprintf("welfare-%s-%d", id, due.UnixNano())
		w := o.Rounds[id]
		if w.Key != key || w.Sender != sender || w.User != r.User {
			w = welfareRound{User: r.User, Sender: sender, Key: key, Checked: checked, Status: status, Anchor: anchor, Next: now}
			o.Rounds[id] = w
		}
		if w.receipt(receipt, now) {
			o.Rounds[id] = w
			if err := o.save(s); err != nil {
				slog.Error("Cannot persist welfare receipt")
				go centralNotice(s, "Check storage failure "+id)
			}
			if w.Sent == 3 {
				d.scheduleEscalation(s, id, w)
			}
		}
		if now.Before(w.Next) {
			continue
		}
		if w.Sent == 3 {
			d.escalate(s, id, w, now)
			continue
		}
		if now.Sub(w.Next) > time.Minute && !d.seen[w.token()] {
			d.seen[w.token()] = true
			go centralNotice(s, "Status check transmission unconfirmed "+id)
		}
		phrase := []string{"Status check. Are you okay?", "Second status check. Are you okay?", "Final status check. Confirm your safety now."}[w.Sent]
		rows = append(rows, map[string]string{"id": w.token(), "to": sender, "text": centralSpell(id) + ", Central. " + phrase})
	}
	return rows
}
func (d *centralDesk) scheduleEscalation(s *Server, id string, w welfareRound) {
	time.AfterFunc(time.Until(w.Next), func() { d.Lock(); defer d.Unlock(); d.escalate(s, id, w, time.Now()) })
}
func (d *centralDesk) escalate(s *Server, id string, w welfareRound, now time.Time) {
	if w.Sent != 3 || now.Before(w.Next) || d.ops.Rounds[id].Key != w.Key || d.config.Mode != "live" || d.config.Accounts[w.Sender] != w.User || s.centralDutyUnits()[id] != w.User {
		return
	}
	r := d.ops.Rules[id]
	s.Eng.Read(func(st *cad.State) {
		if last := st.EntryWatch(id); !last.IsZero() {
			r = entryRule(w.User, last)
		}
	})
	if r.User != w.User || fmt.Sprintf("welfare-%s-%d", id, r.due(now, w.Checked, w.Anchor).UnixNano()) != w.Key {
		return
	}
	number, count, err := s.Eng.CentralMissedChecks(w.Key, id, w.Checked, w.Status)
	if err != nil || number != "" && count == 0 {
		if !d.seen["failed-"+w.Key] {
			d.seen["failed-"+w.Key] = true
			go centralNotice(s, "Priority one dispatch needs review "+id+" "+number)
		}
	}
}

func entryRule(user string, last time.Time) checkRule {
	return checkRule{User: user, Every: 2, Changed: last}
}
