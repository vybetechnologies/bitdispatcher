package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
)

type lasMail struct{ to, subject, body string }
type lasMailer struct {
	key, from string
	client    *http.Client
	queue     chan lasMail
	stop      context.CancelFunc
}

func (m *lasMailer) send(ctx context.Context, to, subject, body string) error {
	return m.sendFile(ctx, to, subject, body, "", "")
}
func (m *lasMailer) sendFile(ctx context.Context, to, subject, body, file, content string) error {
	return m.sendOnce(ctx, to, subject, body, file, content, "")
}
func (m *lasMailer) sendOnce(ctx context.Context, to, subject, body, file, content, key string) error {
	data := map[string]any{"from": m.from, "to": []string{to}, "subject": subject, "text": body}
	if file != "" {
		data["attachments"] = []map[string]string{{"filename": file, "content": content}}
	}
	payload, _ := json.Marshal(data)
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.resend.com/emails", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.key)
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	req.Header.Set("User-Agent", "LAS-CAD/1.0")
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return errors.New("Resend rejected delivery: " + resp.Status)
	}
	return nil
}
func (m *lasMailer) enqueue(to, subject, body string) {
	select {
	case m.queue <- lasMail{to, "LAS CAD — " + subject, body}:
	default:
		slog.Warn("CAD mail queue full")
	}
}

const staffBody = "\n\nSign in at https://cad.lakesareasecurity.com to review. If you did not expect this activity, contact your LAS administrator."

func (s *Server) accountNotice(name, subject string) {
	if s.mailer == nil || s.isTraining {
		return
	}
	for _, u := range s.Auth.List() {
		if u.Username == name && !u.Demo && u.Email != "" {
			s.mailer.enqueue(u.Email, subject, subject+"."+staffBody)
			return
		}
	}
}

var operationsMail = map[string]string{
	cad.EvCivilAlert: "Civil service safety alert — open Civil Service immediately",
	cad.EvIncCreated: "New call for service", cad.EvIncDispatch: "Unit dispatched", cad.EvIncClosed: "Incident closed",
	cad.EvEmergency: "Unit emergency", cad.EvEmergencyAck: "Unit emergency acknowledged",
	cad.EvBOLOSaved: "BOLO issued or updated", cad.EvBOLOCancelled: "BOLO cancelled",
	cad.EvReportStatus: "Report status changed", cad.EvReportCertified: "Report certified",
}

func (s *Server) emailRoutes() {
	if s.isTraining {
		return
	}
	key, from := os.Getenv("LAS_RESEND_API_KEY"), os.Getenv("LAS_MAIL_FROM")
	if key != "" && from != "" && s.Auth != nil && s.Eng != nil {
		ctx, cancel := context.WithCancel(context.Background())
		m := &lasMailer{key: key, from: from, client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, queue: make(chan lasMail, 128), stop: cancel}
		s.mailer = m
		active := s.activeAlert(ctx, os.Getenv("LAS_ACTIVE911_TO"))
		events := s.Eng.Subscribe()
		go func() {
			defer s.Eng.Unsubscribe(events)
			for {
				select {
				case <-ctx.Done():
					return
				case n := <-events:
					if active != nil {
						active(n)
					}
					subject := operationsMail[n.Type]
					if n.CitationChange != "" {
						subject = n.CitationChange
					}
					if subject == "" {
						continue
					}
					for _, u := range s.Auth.List() {
						if u.Notify && !u.Disabled && !u.Demo && u.Email != "" && auth.AtLeast(u.Role, auth.Supervisor) {
							m.enqueue(u.Email, subject, subject+".\n\nReview in CAD: https://cad.lakesareasecurity.com")
						}
					}
				}
			}
		}()
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case msg := <-m.queue:
					if err := m.send(ctx, msg.to, msg.subject, msg.body); err != nil {
						slog.Warn("CAD notification delivery failed", "error", err)
					}
					select {
					case <-ctx.Done():
						return
					case <-time.After(600 * time.Millisecond):
					}
				}
			}
		}()
	}
	s.mux.HandleFunc("POST /api/auth/forgot-password", func(w http.ResponseWriter, r *http.Request) {
		if s.mailer == nil {
			fail(w, 503, "Email recovery is unavailable. Contact your administrator.")
			return
		}
		var b struct{ Username string }
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if !readJSON(w, r, &b) {
			return
		}
		if to, code := s.Auth.BeginRecovery(b.Username); to != "" {
			s.mailer.enqueue(to, "Password reset code", "Enter this code on the LAS CAD sign-in screen within 10 minutes:\n\n"+code+"\n\nDo not share this code. If you did not request a reset, ignore this email.")
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	s.mux.HandleFunc("POST /api/auth/reset-password", func(w http.ResponseWriter, r *http.Request) {
		if s.mailer == nil {
			fail(w, 503, "Email recovery unavailable")
			return
		}
		var b struct{ Username, Code, Password string }
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if !readJSON(w, r, &b) {
			return
		}
		name := strings.ToLower(strings.TrimSpace(b.Username))
		if err := s.Auth.FinishRecovery(name, strings.TrimSpace(b.Code), b.Password); err != nil {
			fail(w, 422, err.Error())
			return
		}
		s.Eng.Record(cad.SystemActor, cad.EvPasswordRecovered, map[string]string{"kind": "password-recovered", "username": name})
		s.accountNotice(name, "Your CAD password was reset")
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
