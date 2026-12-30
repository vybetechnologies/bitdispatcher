package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"github.com/gorilla/websocket"
)

type livePhone struct {
	ID, URL string
	Until   time.Time
}

func (d *centralDesk) bindPhone(n, id, raw string, now time.Time) {
	if d.phoneAudio == nil {
		d.phoneAudio = map[string]livePhone{}
	}
	for k, v := range d.phoneAudio {
		if !now.Before(v.Until) {
			delete(d.phoneAudio, k)
		}
	}
	if _, ok := d.phoneAudio[n]; !ok && centralID.MatchString(id) {
		d.phoneAudio[n] = livePhone{id, raw, now.Add(time.Hour)}
	}
}
func validListenURL(raw, id string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "wss" && u.User == nil && u.Port() == "" && strings.HasSuffix(u.Hostname(), ".vapi.ai") && u.Path == "/"+id+"/listen" && u.RawPath == "" && u.Fragment == ""
}
func (p livePhone) endpoint(ctx context.Context) string {
	if validListenURL(p.URL, p.ID) {
		return p.URL
	}
	key := os.Getenv("LAS_VAPI_KEY")
	if key == "" || !centralID.MatchString(p.ID) {
		return ""
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.vapi.ai/call/"+p.ID, nil)
	req.Header.Set("User-Agent", "LAS-CAD/1.0")
	req.Header.Set("Authorization", "Bearer "+key)
	client := http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var v struct {
		ID, Status, Type string
		Monitor          struct{ ListenURL string }
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&v) != nil || v.ID != p.ID || v.Type != "inboundPhoneCall" || v.Status != "in-progress" || !validListenURL(v.Monitor.ListenURL, p.ID) {
		return ""
	}
	return v.Monitor.ListenURL
}

type listenFormat struct {
	Type, Encoding, Container string
	SampleRate, Channels      int
}

func (f listenFormat) valid() bool {
	return f.Type == "start" && f.Encoding == "linear16" && f.Container == "raw" && (f.Channels == 1 || f.Channels == 2) && f.SampleRate >= 8000 && f.SampleRate <= 48000
}
func (d *centralDesk) listenRoute(s *Server) {
	s.recordingRoute()
	s.handle("POST /api/mdt/listen/{number}", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		w.Header().Set("Cache-Control", "private, no-store")
		unit, ok := s.mdtUnit(w, r, se)
		if !ok {
			return
		}
		n := r.PathValue("number")
		d.Lock()
		p := d.phoneAudio[n]
		d.Unlock()
		permitted := func() bool {
			current, ok := s.Auth.Session(sessionOf(r))
			if !ok || current.Locked || current.Training || current.Username != se.Username || current.Role != se.Role || s.centralDutyUnits()[unit] != se.Username {
				return false
			}
			d.Lock()
			live := d.config.Mode == "live" && p.ID != "" && d.phoneAudio[n] == p && time.Now().Before(p.Until)
			d.Unlock()
			assigned := false
			if live {
				s.Eng.Read(func(st *cad.State) { assigned = activeRadioCall(st, unit) == n })
			}
			return assigned
		}
		if !permitted() {
			w.WriteHeader(404)
			return
		}
		target := p.endpoint(r.Context())
		if target == "" {
			w.WriteHeader(410)
			return
		}
		h := http.Header{}
		if k := os.Getenv("LAS_VAPI_PUBLIC_KEY"); k != "" {
			h.Set("Authorization", "Bearer "+k)
		}
		dial := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
		conn, resp, err := dial.DialContext(r.Context(), target, h)
		if err != nil {
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			w.WriteHeader(502)
			return
		}
		defer conn.Close()
		stop := context.AfterFunc(r.Context(), func() { conn.Close() })
		defer stop()
		conn.SetReadLimit(1 << 20)
		var f listenFormat
		conn.SetReadDeadline(time.Now().Add(6 * time.Second))
		kind, b, err := conn.ReadMessage()
		if err != nil || kind != websocket.TextMessage || json.Unmarshal(b, &f) != nil || !f.valid() || !permitted() {
			w.WriteHeader(502)
			return
		}
		fl, ok := w.(http.Flusher)
		if !ok {
			w.WriteHeader(503)
			return
		}
		if s.Eng.AddNote(a, n, unit+" opened listen-only dispatch audio.", false) != nil {
			w.WriteHeader(503)
			return
		}
		defer s.Eng.AddNote(a, n, unit+" stopped listening to dispatch audio.", false)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("X-Audio-Rate", strconv.Itoa(f.SampleRate))
		w.Header().Set("X-Audio-Channels", strconv.Itoa(f.Channels))
		w.WriteHeader(200)
		fl.Flush()
		next := time.Now()
		for {
			conn.SetReadDeadline(time.Now().Add(15 * time.Second))
			kind, b, err = conn.ReadMessage()
			if err != nil {
				return
			}
			if !time.Now().Before(next) {
				if !permitted() {
					return
				}
				next = time.Now().Add(500 * time.Millisecond)
			}
			if kind != websocket.BinaryMessage {
				continue
			}
			if len(b)%(2*f.Channels) != 0 || len(b) > 2*f.Channels*f.SampleRate {
				return
			}
			if _, err = w.Write(b); err != nil {
				return
			}
			fl.Flush()
		}
	})
}
