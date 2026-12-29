package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"

	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCitationPrivateLifecycleAndPublicDisclosure(t *testing.T) {
	ts, s, pw := newServer(t)
	s.LAS = true
	s.citationRoutes()
	a := cad.Actor{User: "admin", Role: "admin"}
	people, _, err := s.Eng.SaveLASRecords(a, []cad.LASRecord{{Kind: "person", Source: "Fixture", Person: &cad.Person{Name: "Test Subject", Role: "subject", DOB: "1980-01-01", SSN: "123456789", Address: "Private subject address"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Eng.SaveCitationOffense(a, cad.CitationOffense{Code: "TEST", Description: "<script>fixture</script>", Authority: "government-delegation", Active: true}); err != nil {
		t.Fatal(err)
	}
	admin := login(t, ts, "admin", pw["admin"])
	code, body := admin.do("POST", "/api/citations", cad.Citation{PersonID: people[0].ID, Authority: "government-delegation", AuthorityRef: "Synthetic delegation reference", Location: "Synthetic property", Occurred: time.Now().UTC().Format(time.RFC3339), Violations: []cad.CitationViolation{{Code: "TEST", Description: "<script>fixture</script>"}}}, true)
	if code != 200 {
		t.Fatal(code, string(body))
	}
	var draft cad.Citation
	json.Unmarshal(body, &draft)
	public := func(path string, data any) (int, []byte) {
		t.Helper()
		b, _ := json.Marshal(data)
		r, err := ts.Client().Post(ts.URL+path, "application/json", strings.NewReader(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		payload, _ := io.ReadAll(r.Body)
		return r.StatusCode, payload
	}
	if code, _ := public("/api/public/citations/lookup", map[string]string{"number": draft.Number, "code": ""}); code != 404 {
		t.Fatal("draft public")
	}
	code, body = admin.do("POST", "/api/citations/"+draft.Number+"/issue", map[string]int{"version": draft.Version}, true)
	if code != 200 {
		t.Fatal(code, string(body))
	}
	var issued cad.Citation
	json.Unmarshal(body, &issued)
	code, body = public("/api/public/citations/lookup", map[string]string{"number": issued.Number, "code": issued.AccessCode})
	if code != 200 || strings.Contains(string(body), "123-45-6789") || strings.Contains(string(body), "Private subject address") || strings.Contains(string(body), "accessCode") || strings.Contains(string(body), "personId") {
		t.Fatal("public citation leaks unrelated private data", code, string(body))
	}
	code, body = admin.do("GET", "/api/citations/"+draft.Number+"/print", nil, true)
	if code != 200 || strings.Contains(string(body), "<script>fixture</script>") || !strings.Contains(string(body), "NO FINE ASSESSED") {
		t.Fatal("unsafe or missing printable copy")
	}
	code, body = admin.do("GET", "/api/citations?person="+people[0].ID, nil, true)
	if code != 200 || !strings.Contains(string(body), draft.Number) {
		t.Fatal("person violation history missing")
	}
	req := httptest.NewRequest("GET", "https://citations.lakesareasecurity.com/api/auth/me", nil)
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != 404 {
		t.Fatal("citation host exposes CAD API", rr.Code)
	}
}
func TestSquareSignature(t *testing.T) {
	body := []byte(`{"event_id":"test"}`)
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write([]byte("https://cad.lakesareasecurity.com/api/public/citations/square-webhook"))
	mac.Write(body)
	header := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if !verifySquare(body, header, "secret") || verifySquare([]byte("{}"), header, "secret") || verifySquare(body, header, "wrong") {
		t.Fatal("signature verification")
	}
	for _, bad := range []string{"https://square.link.evil/u/fake", "https://other@square.link/u/test", "http://square.link/u/fake"} {
		if validSquareCheckout(bad) {
			t.Fatal(bad)
		}
	}
}
