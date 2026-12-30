package api

import (
	"encoding/json"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"io"
	"net/http"

	"os"
	"strings"
	"time"
)

type recordingInfo struct{ ID, Type, PhoneNumberID, Status string }

func (v recordingInfo) location(id, line string) string {
	if id == "" || !centralID.MatchString(id) || line == "" || v.ID != id || v.PhoneNumberID != line || v.Status != "ended" || v.Type != "inboundPhoneCall" {
		return ""
	}
	return "https://api.vapi.ai/call/" + id + "/mono-recording"
}
func (s *Server) recordingRoute() {
	s.handle("POST /api/mdt/recording/{number}", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		w.Header().Set("Cache-Control", "private, no-store")
		unit, ok := s.mdtUnit(w, r, se)
		if !ok {
			return
		}
		n := r.PathValue("number")
		permitted := func() bool {
			current, ok := s.Auth.Session(sessionOf(r))
			if !ok || current.Locked || current.Training || current.Username != se.Username || current.Role != se.Role || s.centralDutyUnits()[unit] != se.Username {
				return false
			}
			assigned := false
			s.Eng.Read(func(st *cad.State) { assigned = activeRadioCall(st, unit) == n })
			return assigned
		}
		if !permitted() {
			w.WriteHeader(403)
			return
		}
		var id string
		s.Eng.Read(func(st *cad.State) { id = st.CentralPhoneID(n, time.Now()) })
		if !centralID.MatchString(id) {
			w.WriteHeader(404)
			return
		}
		client := http.Client{Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, _ := http.NewRequestWithContext(r.Context(), "GET", "https://api.vapi.ai/call/"+id, nil)
		req.Header.Set("Authorization", "Bearer "+os.Getenv("LAS_VAPI_KEY"))
		req.Header.Set("User-Agent", "LAS-CAD/1.0")
		res, err := client.Do(req)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer res.Body.Close()
		var info recordingInfo
		if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&info) != nil {
			w.WriteHeader(502)
			return
		}
		target := info.location(id, os.Getenv("LAS_VAPI_PHONE_ID"))
		if target == "" {
			w.WriteHeader(404)
			return
		}
		req, err = http.NewRequestWithContext(r.Context(), "GET", target, nil)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		req.Header.Set("User-Agent", "LAS-CAD/1.0")
		req.Header.Set("Authorization", "Bearer "+os.Getenv("LAS_VAPI_KEY"))
		client.CheckRedirect = audioRedirect
		audio, err := client.Do(req)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer audio.Body.Close()
		if audio.StatusCode == 404 {
			w.WriteHeader(404)
			return
		}
		if audio.StatusCode != 200 || !permitted() {
			w.WriteHeader(502)
			return
		}
		typ := strings.Split(audio.Header.Get("Content-Type"), ";")[0]
		switch typ {
		case "audio/wav", "audio/x-wav", "audio/mpeg", "audio/mp4", "audio/ogg", "application/octet-stream":
		default:
			w.WriteHeader(502)
			return
		}
		if s.Eng.AddNote(a, n, unit+" requested playback of dispatch call.", false) != nil {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", typ)
		io.Copy(w, io.LimitReader(audio.Body, 128<<20))
	})
}

func audioRedirect(next *http.Request, via []*http.Request) error {
	next.Header.Del("Authorization")
	next.Header.Del("Referer")
	u := next.URL
	if len(via) != 1 || u.Scheme != "https" || u.Port() != "" || u.User != nil {
		return http.ErrUseLastResponse
	}
	h := u.Hostname()
	if strings.HasSuffix(h, ".vapi.ai") || strings.HasSuffix(h, ".amazonaws.com") || strings.HasSuffix(h, ".cloudfront.net") || h == "storage.googleapis.com" || strings.HasSuffix(h, ".storage.googleapis.com") || strings.HasSuffix(h, ".r2.cloudflarestorage.com") {
		return nil
	}
	return http.ErrUseLastResponse
}
