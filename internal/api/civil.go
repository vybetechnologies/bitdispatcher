package api

import (
	"encoding/json"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http"
	"strings"
	"time"
)

func (s *Server) civilStaff() map[string]string {
	out := map[string]string{}
	for _, u := range s.Auth.List() {
		if auth.AtLeast(u.Role, auth.Process) && !u.Disabled && !u.Demo {
			out[u.Username] = u.Name
		}
	}
	return out
}

func (s *Server) civilRoutes() {
	if s.LAS && !s.isTraining {
		stop := make(chan struct{})
		s.civilStop = stop
		go func() {
			tick := time.NewTicker(10 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return
				case <-tick.C:
					s.checkCivilTimers()
				}
			}
		}()
	}
	list := func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		jobs := []*cad.CivilJob{}
		shifts := map[string]*cad.CivilShift{}
		staff := map[string]string{se.Username: se.Name}
		manager := r.URL.Path == "/api/civil/manage"
		if manager {
			staff = s.civilStaff()
		}
		var body []byte
		s.Eng.Read(func(st *cad.State) {
			for _, p := range st.Civil.Jobs {
				if manager || p.Assigned == se.Username {
					jobs = append(jobs, p)
				}
			}
			for name, v := range st.Civil.Staff {
				if manager || name == se.Username {
					shifts[name] = v
				}
			}
			body, _ = json.Marshal(map[string]any{"jobs": jobs, "shifts": shifts, "staff": staff, "username": se.Username, "tiles": s.Tiles != nil, "attribution": st.Settings.MapAttribution, "admin": se.Role == auth.Admin, "supervisor": manager && auth.AtLeast(se.Role, auth.Supervisor)})
		})
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(body)
	}
	action := func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		var x cad.CivilAction
		if !readJSON(w, r, &x) {
			return
		}
		manager := r.URL.Path == "/api/civil/manage"
		if manager {
			if x.Kind == "Dispatch" {
				var details *cad.CivilJob
				s.Eng.Read(func(st *cad.State) {
					j := st.Civil.Jobs[x.Job]
					if j != nil && j.Revision == x.Revision && (j.Status == "Unassigned" || j.Status == "Declined") {
						if sh := st.Civil.Staff[x.User]; sh != nil && sh.Alert != "" {
							return
						}
						v := *j
						v.Assigned = x.User
						v.History = nil
						details = &v
					}
				})
				if details == nil {
					fail(w, 409, "Refresh the queue and verify server safety")
					return
				}
				x = cad.CivilAction{Kind: "Assign", User: x.User, Key: x.Key, Job: x.Job, Revision: x.Revision, Details: details}
			}
			if x.Kind != "Assign" && x.Kind != "Message" && !(auth.AtLeast(se.Role, auth.Supervisor) && (x.Kind == "Resolve" || x.Kind == "Certification" || x.Kind == "Milestone")) {
				fail(w, 403, "unavailable")
				return
			}
			if _, ok := s.civilStaff()[x.User]; !ok {
				fail(w, 400, "choose an active process server")
				return
			}
		} else if x.Kind == "Assign" || x.Kind == "Certification" || x.Kind == "Resolve" || x.Kind == "Overdue" {
			fail(w, 403, "unavailable")
			return
		}
		if d := x.Details; d != nil {
			if err := cad.ValidatePersonRecordDetails(&cad.Person{Photo: d.Photo}); err != nil {
				fail(w, 400, err.Error())
				return
			}
			if manager && d.Lat == 0 && d.Lon == 0 {
				if lat, lon, ok := s.geocode(r.Context(), d.Home); ok {
					d.Lat = lat
					d.Lon = lon
				}
			}
		}
		if err := cad.ValidatePersonRecordDetails(&cad.Person{Photo: x.Photo}); err != nil {
			fail(w, 400, err.Error())
			return
		}
		done(w, s.Eng.Civil(a, x, manager))
	}
	s.handle("GET /api/civil/updates", auth.Process, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		fl, ok := w.(http.Flusher)
		if !ok {
			fail(w, 500, "streaming unsupported")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		events := s.Eng.Subscribe()
		defer s.Eng.Unsubscribe(events)
		tick := time.NewTicker(20 * time.Second)
		defer tick.Stop()
		fmt.Fprint(w, ": ready\n\n")
		fl.Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-s.quit:
				return
			case <-tick.C:
				if cur, ok := s.Auth.Session(sessionOf(r)); !ok || !auth.AtLeast(cur.Role, auth.Process) || cur.Locked {
					return
				}
				fmt.Fprint(w, ": ping\n\n")
				fl.Flush()
			case n := <-events:
				if n.CivilUser == a.User && n.Actor != a.User {
					fmt.Fprint(w, "data: update\n\n")
					fl.Flush()
				}
			}
		}
	})
	s.civilDocumentRoutes()
	s.handle("GET /api/civil/dispatch", auth.Dispatcher, s.civilDispatch)
	s.handle("GET /api/civil/manage", auth.Dispatcher, list)
	s.handle("POST /api/civil/manage", auth.Dispatcher, action)
	s.handle("GET /api/civil/jobs", auth.Process, list)
	s.handle("POST /api/civil/jobs", auth.Process, action)
	s.handle("POST /api/civil/jobs/{id}/people", auth.Process, s.civilSearch)
}
func (s *Server) checkCivilTimers() {
	var due []cad.CivilAction
	now := s.Eng.Now()
	s.Eng.Read(func(st *cad.State) {
		for name, sh := range st.Civil.Staff {
			if !sh.Due.IsZero() && !now.Before(sh.Due) {
				due = append(due, cad.CivilAction{User: name, Job: sh.Job, Key: fmt.Sprintf("timer-%s-%d", name, sh.Due.UnixNano()), Kind: "Overdue"})
			}
		}
	})
	for _, x := range due {
		_ = s.Eng.Civil(cad.SystemActor, x, true)
	}
}

func (s *Server) civilSearch(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
	var b struct {
		Name, DOB, Purpose string
		lookupAddress
	}
	if !readJSON(w, r, &b) {
		return
	}
	if b.Purpose != "Civil service of process" || len([]rune(strings.ReplaceAll(lookupName(b.Name), " ", ""))) < 3 || len(lookupName(b.Name)) > 120 {
		fail(w, 400, "enter a name and confirm civil service purpose")
		return
	}
	hits, message, err := s.civilPeople(r, a, se.Username, r.PathValue("id"), b.Name, b.DOB, b.Purpose, b.lookupAddress)
	if err != "" {
		fail(w, 403, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"items": hits, "message": message})
}
func (s *Server) civilPeople(r *http.Request, a cad.Actor, user, id, name, dob, purpose string, addresses ...lookupAddress) ([]map[string]any, string, string) {
	only := ""
	q := lookupName(name)
	if len([]rune(strings.ReplaceAll(q, " ", ""))) < 3 || len(q) > 120 || purpose != "Civil service of process" {
		return nil, "", "enter a name and confirm civil service purpose"
	}
	agency := firstNonEmpty(a.Agency, "LAS")
	allowed := false
	hits := []map[string]any{}
	now := s.Eng.Now()
	eligible := func(v cad.LASRecord) bool {
		return !v.Restricted && !v.Archived && (v.Agency == "" || strings.EqualFold(v.Agency, agency))
	}
	lookup := func(st *cad.State) {
		allowed = st.Civil.Jobs[id].ActiveFor(user)
		if !allowed {
			return
		}
		for _, rec := range st.LASRecords {
			if only != "" && rec.ID != only {
				continue
			}
			if rec.Kind != "person" || !eligible(rec) || dob != "" && dob != rec.DOB {
				continue
			}
			p := cad.LASRecordPerson(rec)
			if !lookupNameMatches(q, p) || lookupMinor(rec.DOB, p.ApproxAge, now) {
				continue
			}
			details := []string{}
			add := func(v string) {
				if strings.TrimSpace(v) != "" {
					details = append(details, v)
				}
			}
			job := st.Civil.Jobs[id]
			if p.Address != "" {
				confidence := "Unconfirmed address"
				if lookupName(p.Address) == lookupName(job.Home) {
					confidence = "Address matches job"
				}
				if rec.DOB != "" && job.DOB == rec.DOB && lookupName(p.Address) == lookupName(job.Home) {
					confidence = "Address and DOB match job"
				}
				add(confidence + " · current presence unknown")
			}
			add(p.Phone)
			for _, ph := range p.Phones {
				if ph.Number != p.Phone {
					add(ph.Number)
				}
			}
			if p.Employer != nil {
				add(strings.Join([]string{p.Employer.Name, p.Employer.Address, p.Employer.Phone}, " "))
			}
			for _, rel := range rec.Relationships {
				if other, ok := st.LASRecords[rel.PersonID]; ok && eligible(other) && other.Kind == "person" && !lookupMinor(other.DOB, cad.LASRecordPerson(other).ApproxAge, now) {
					add(rel.Type + " · " + other.Name)
				}
			}
			for _, v := range st.LASRecords {
				if v.Kind == "vehicle" && v.RegisteredOwnerID == rec.ID && eligible(v) {
					add(strings.Join([]string{v.Year, v.Make, v.Model, v.Color, v.Plate}, " "))
				}
			}
			safety := []string{}
			for _, f := range st.LASPersonFlags(rec.ID, p, now) {
				switch strings.ToLower(f.Category) {
				case "weapons", "weapon", "violent", "violence", "dog", "dogs", "protective-order", "gated", "violent-history", "known-weapons", "gated-access", "dangerous-dog":
					safety = append(safety, f.Category)
				}
			}
			for _, c := range append(append([]cad.RecordCaution{}, p.Cautions...), rec.Cautions...) {
				switch strings.ToLower(c.Type) {
				case "weapons", "weapon", "violent", "violence", "dog", "dogs", "protective-order", "gated", "violent-history", "known-weapons", "gated-access", "dangerous-dog":
					safety = append(safety, c.Type)
				}
			}
			if len(safety) == 0 && (rec.Safety || p.Safety || len(st.LASPersonFlags(rec.ID, p, now)) > 0) {
				safety = append(safety, "Review safety with dispatch before contact")
			}
			hits = append(hits, map[string]any{"name": rec.Name, "dob": rec.DOB, "aliases": p.Aliases, "address": p.Address, "details": details, "safety": safety, "photo": p.Photo})
			if len(hits) >= 25 {
				break
			}
		}
	}
	s.Eng.Read(lookup)
	if !allowed {
		return nil, "", "an accepted job is required"
	}
	if err := s.Eng.Record(a, cad.EvRecordsViewed, map[string]any{"what": "civil person search", "job": id, "purpose": purpose, "local": len(hits)}); err != nil {
		return nil, "", "Cannot log search"
	}
	message := ""
	if len(hits) == 0 && len(addresses) > 0 {
		saved, msg := s.skipFallback(r.Context(), a, name, dob, agency, addresses[0], func(st *cad.State) bool { return st.Civil.Jobs[id].ActiveFor(user) })
		message = msg
		if len(saved) > 0 {
			dob = ""
			q = lookupName(saved[0].Name)
			only = saved[0].ID
		}
		s.Eng.Read(lookup)
		if !allowed {
			return nil, "", "job no longer assigned"
		}
	}
	s.Eng.Read(func(st *cad.State) { allowed = st.Civil.Jobs[id].ActiveFor(user) })
	if !allowed {
		return nil, "", "job no longer assigned"
	}
	return hits, message, ""
}
