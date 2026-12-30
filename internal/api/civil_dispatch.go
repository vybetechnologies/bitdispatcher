package api

import (
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http"
	"sort"
	"time"
)

func (s *Server) civilDispatch(w http.ResponseWriter, r *http.Request, _ *auth.Session, _ cad.Actor) {
	type row struct {
		User, Name, Duty, Job, Alert string
		Due                          time.Time
		GPS                          *cad.CivilPoint
		Messages                     []cad.CivilAction
	}
	type job struct {
		ID, Assigned, Status, Deadline, Priority, Document string
		Revision                                           int
	}
	staff := []row{}
	jobs := []job{}
	users := s.civilStaff()
	s.Eng.Read(func(st *cad.State) {
		for user, name := range users {
			sh := st.Civil.Staff[user]
			v := row{User: user, Name: name, Duty: "Off Duty"}
			if sh != nil {
				v.Duty, v.Alert, v.Due, v.Job = sh.Duty, sh.Alert, sh.Due, sh.Job
				if sh.GPS != nil && (sh.Duty != "Off Duty" || sh.Alert != "") {
					p := *sh.GPS
					v.GPS = &p
				}
				for i := len(sh.History) - 1; i >= 0 && len(v.Messages) < 3; i-- {
					h := sh.History[i]
					if h.Kind == "Message" {
						v.Messages = append([]cad.CivilAction{{By: h.By, Note: h.Note, At: h.At}}, v.Messages...)
					}
				}
			}
			staff = append(staff, v)
		}
		for _, j := range st.Civil.Jobs {
			if j.Status != "Served" && j.Status != "Returned" {
				jobs = append(jobs, job{j.ID, j.Assigned, j.Status, j.Deadline, j.Priority, j.Document, j.Revision})
			}
		}
	})
	sort.Slice(staff, func(i, j int) bool {
		a, b := staff[i], staff[j]
		if (a.Alert != "") != (b.Alert != "") {
			return a.Alert != ""
		}
		if (a.Duty == "Off Duty") != (b.Duty == "Off Duty") {
			return a.Duty != "Off Duty"
		}
		return a.User < b.User
	})
	sort.Slice(jobs, func(i, j int) bool {
		if jobs[i].Deadline == jobs[j].Deadline {
			return jobs[i].ID < jobs[j].ID
		}
		return jobs[i].Deadline < jobs[j].Deadline
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"staff": staff, "jobs": jobs})
}
