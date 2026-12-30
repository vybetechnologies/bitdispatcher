package api

import (
	"encoding/json"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"github.com/biodream-llc/bitdispatcher/internal/ng911"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type mailCapture chan string

func (ch mailCapture) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	ch <- string(b)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
}

func TestLASMailDelivery(t *testing.T) {
	ts, s, _ := newServer(t)
	t.Setenv("LAS_RESEND_API_KEY", "fixture")
	t.Setenv("LAS_MAIL_FROM", "cad@example.invalid")
	t.Setenv("LAS_ACTIVE911_TO", "fixture@alert.active911.com")
	t.Setenv("LAS_ACTIVE911_MANAGEMENT", "ZZ")
	t.Setenv("LAS_ACTIVE911_USERS", "")
	s.LAS = true
	s.emailRoutes()
	ch := make(mailCapture, 8)
	s.mailer.client.Transport = ch
	addr := "officer@example.invalid"
	notify := true
	if err := s.Auth.SaveAccount("admin", "admin", "admin", "", false, &addr, &notify); err != nil {
		t.Fatal(err)
	}
	receive := func() string {
		t.Helper()
		select {
		case b := <-ch:
			if !strings.Contains(b, addr) {
				t.Fatal("wrong recipient")
			}
			return b
		case <-time.After(5 * time.Second):
			t.Fatal("missing email")
		}
		return ""
	}
	post := func(path, body string) {
		t.Helper()
		res, err := ts.Client().Post(ts.URL+"/api/auth/"+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatal(res.StatusCode)
		}
	}
	post("forgot-password", `{"username":"admin"}`)
	var m struct{ Text string }
	if err := json.Unmarshal([]byte(receive()), &m); err != nil {
		t.Fatal(err)
	}
	code := strings.Split(m.Text, "\n\n")[1]
	post("reset-password", `{"username":"admin","password":"test-changed-password","code":"`+code+`"}`)
	if msg := receive(); strings.Contains(msg, code) || !strings.Contains(msg, "password was reset") {
		t.Fatal("bad confirmation")
	}
	if err := s.Eng.SaveCallType(cad.SystemActor, cad.LASCallTypes()[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Eng.CreateIncident(cad.SystemActor, cad.NewIncident{Type: "PATROL", Location: &ng911.Location{Address: "PRIVATE STREET", Lat: ptr(46.87), Lon: ptr(-96.8)}, Narrative: "PRIVATE NARRATIVE"}); err != nil {
		t.Fatal(err)
	}
	centralNotice(s, "Unacknowledged dispatch")
	if _, err := s.Eng.RaiseEmergency(cad.RadioActor, cad.Emergency{Unit: "A"}); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-ch:
		if !strings.Contains(msg, "ZZfixture@alert.active911.com") || strings.Contains(msg, addr) {
			t.Fatal("expected ActiveAlert gateway only")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing ActiveAlert page")
	}
	s.accountNotice("admin", "New CAD sign-in")
	if !strings.Contains(receive(), "New CAD sign-in") {
		t.Fatal("operational email reached individual user")
	}
}
