package api

import (
	"encoding/json"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

var clipID = regexp.MustCompile("^[a-f0-9]{32}$")

const retention = 90 * 24 * time.Hour

var radioZone = func() *time.Location {
	z, e := time.LoadLocation("America/Chicago")
	if e != nil {
		return time.Local
	}
	return z
}()

func (s *Server) clipDir() string { return filepath.Join(s.DataDir, "radio-clips") }
func (s *Server) purgeRadio() {
	files, _ := os.ReadDir(s.clipDir())
	for _, f := range files {
		if id, ok := strings.CutSuffix(f.Name(), ".ogg"); ok && clipID.MatchString(id) {
			if info, e := f.Info(); e == nil && time.Since(info.ModTime()) >= retention {
				os.Remove(filepath.Join(s.clipDir(), f.Name()))
			}
		}
	}
}
func (d *centralDesk) radioUpdate(s *Server, w http.ResponseWriter, r *http.Request) {
	var x struct {
		Sender, Channel, ID, Number, Transcript string
		At                                      int64
		Confidence                              float64
		Audio                                   []byte
		Direct, Strain                          bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 5<<20)).Decode(&x) != nil || x.Direct || x.Channel == "" || x.Channel != d.config.Channel || !clipID.MatchString(x.ID) || x.Number == "" || strings.TrimSpace(x.Transcript) == "" || len(x.Transcript) > 16000 || x.Confidence < 0 || x.Confidence > 1 || len(x.Audio) > 0 && !strings.HasPrefix(string(x.Audio), "OggS") {
		w.WriteHeader(400)
		return
	}
	user := d.config.Accounts[x.Sender]
	id := s.Auth.MDTUnitFor(user)
	at := time.UnixMilli(x.At).UTC()
	if d.config.Mode != "live" || user == "" || id == "" || s.centralDutyUnits()[id] != user || d.civilOwner(x.Sender) != "" || time.Since(at) > 150*time.Second || time.Since(at) < -5*time.Second {
		w.WriteHeader(403)
		return
	}
	row := cad.RadioEntry{Unit: id, Officer: user, At: at, ID: x.ID, Transcript: x.Transcript, Confidence: x.Confidence, Source: "LAS Dispatch", Strain: x.Strain}
	path := filepath.Join(s.clipDir(), x.ID+".ogg")
	if len(x.Audio) > 0 && s.DataDir != "" && os.MkdirAll(s.clipDir(), 0700) == nil {
		if f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600); e == nil {
			_, err := f.Write(x.Audio)
			row.Audio = f.Close() == nil && err == nil
			if !row.Audio {
				os.Remove(path)
			} else {
				os.Chtimes(path, at, at)
			}
		}
	}
	saved, err := s.Eng.LogRadio(x.Number, row)
	if err != nil {
		if row.Audio && saved.Audio == false {
			os.Remove(path)
		}
		w.WriteHeader(409)
		return
	}
	hold := false
	if !saved.Urgent && !saved.Strain && len(saved.Tags) == 1 && saved.Tags[0] == "update" {
		s.Eng.Read(func(st *cad.State) { hold = holdRoutineCopy(st, x.Number) })
	}
	writeJSON(w, 200, map[string]any{"holdCopy": hold, "logged": true, "urgent": saved.Urgent, "reply": "Copy, logged " + at.In(radioZone).Format("15 04")})
}
func (s *Server) radioRoutes() {
	if s.DataDir != "" {
		s.purgeRadio()
		go func() {
			t := time.NewTicker(time.Hour)
			defer t.Stop()
			for {
				select {
				case <-s.quit:
					return
				case <-t.C:
					s.purgeRadio()
				}
			}
		}()
	}
	for _, route := range []string{"GET /api/radio-log/{number}", "GET /api/radio-log/{number}/{clip}"} {
		s.handle(route, auth.Dispatcher, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
			w.Header().Set("Cache-Control", "private, no-store")
			var rows []cad.RadioEntry
			s.Eng.Read(func(st *cad.State) { rows = append([]cad.RadioEntry{}, st.RadioLog[r.PathValue("number")]...) })
			clip := r.PathValue("clip")
			var lines []string
			for i, v := range rows {
				rows[i].Audio = v.Audio && time.Since(v.At) < retention && clipID.MatchString(v.ID)
				if rows[i].Audio && clip == v.ID+".ogg" {
					w.Header().Set("Content-Type", "audio/ogg")
					http.ServeFile(w, r, filepath.Join(s.clipDir(), clip))
					return
				}
				for _, p := range [][2]string{{"on scene", "Officer arrived."}, {"contact", "Contact reported."}, {"all clear", "All clear reported."}, {"cleared", "Officer cleared."}} {
					if slices.Contains(v.Tags, p[0]) && v.Confidence >= .75 && !v.Urgent {
						lines = append(lines, v.At.In(radioZone).Format("15:04")+" "+p[1])
					}
				}
			}
			if clip != "" {
				http.NotFound(w, r)
				return
			}
			if len(lines) == 0 && len(rows) > 0 {
				lines = append(lines, "Officer activity recorded.")
			}
			writeJSON(w, 200, map[string]any{"rows": rows, "client": strings.Join(lines, "\n")})
		})
	}
	s.handle("GET /api/radio-analytics", auth.Dispatcher, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		w.Header().Set("Cache-Control", "private, no-store")
		from, e := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
		to, err := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
		if e != nil || err != nil || !to.After(from) {
			w.WriteHeader(400)
			return
		}
		type metric struct {
			Site, Type    string
			Hour, Seconds int
		}
		rows := []metric{}
		s.Eng.Read(func(st *cad.State) {
			for _, j := range st.Incidents {
				if j.Created.Before(from) || !j.Created.Before(to) {
					continue
				}
				site := "Unspecified"
				if j.Location != nil && j.Location.Address != "" {
					site = j.Location.Address
				}
				var start, end time.Time
				for _, u := range j.Units {
					if !u.Dispatched.IsZero() && (start.IsZero() || u.Dispatched.Before(start)) {
						start = u.Dispatched
					}
					if !u.OnScene.IsZero() && (end.IsZero() || u.OnScene.Before(end)) {
						end = u.OnScene
					}
				}
				sec := -1
				if !start.IsZero() && !end.Before(start) {
					sec = int(end.Sub(start).Seconds())
				}
				rows = append(rows, metric{site, j.Type, j.Created.In(radioZone).Hour(), sec})
			}
		})
		writeJSON(w, 200, rows)
	})
}
func radioWarnings(st *cad.State, j *cad.Incident) string {
	if j.Location == nil {
		return ""
	}
	addr := centralAddress(j.Location.Address)
	if addr == "" {
		return ""
	}
	now := time.Now()
	var alerts []string
	for _, i := range st.Incidents {
		if i.Created.Before(j.Created) && i.Location != nil && centralAddress(i.Location.Address) == addr {
			alerts = append(alerts, "Address history.")
			break
		}
	}
	if len(alerts) == 0 {
		for _, h := range st.History {
			if centralAddress(h.Address) == addr {
				alerts = append(alerts, "Address history.")
				break
			}
		}
	}
	for _, p := range st.Premises {
		if centralAddress(p.Address) == addr && (p.Expires == "" || p.Expires >= now.In(radioZone).Format("2006-01-02")) && len(p.Hazards) > 0 {
			alerts = append(alerts, "Hazard on file.")
			break
		}
	}
	for _, p := range st.Papers {
		if p.Kind == "protective-order" && p.Status == cad.PaperActive && (p.Expires.IsZero() || p.Expires.After(now)) && p.Location != nil && centralAddress(p.Location.Address) == addr {
			alerts = append(alerts, "Protective order on file.")
			break
		}
	}
	for _, b := range st.BOLOs {
		if i := st.Incidents[b.Incident]; b.Active(now) && i != nil && i.Location != nil && centralAddress(i.Location.Address) == addr {
			alerts = append(alerts, "Active BOLO.")
			break
		}
	}
	return strings.Join(alerts, " ")
}
