package api

import (
	"bytes"
	"encoding/json"

	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPaidProcessOrder(t *testing.T) {
	for _, x := range []struct {
		c, p, z string
		fee     float64
	}{{"Clay, MN", "Rush", "56560", 195}, {"Cass", "Routine", "58102", 125}, {"Ward", "Rush", "58701", 245}, {"Stark", "Routine", "58601", 175}, {"Hennepin", "Routine", "55401", 0}, {"Cass", "Rush", "56560", 0}} {
		if serviceFee(x.c, x.p, x.z) != x.fee {
			t.Fatal(x)
		}
	}
	_, s, _ := newServer(t)
	s.DataDir = t.TempDir()
	raw, _ := json.Marshal(citationSquareConfig{LocationID: "test"})
	if err := os.WriteFile(filepath.Join(s.DataDir, squareConfigFile), raw, 0600); err != nil {
		t.Fatal(err)
	}
	s.processIntakeRoutes()
	b := &s.intake
	if err := os.Mkdir(filepath.Join(b.dir, "fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	o := &civilOrder{ID: "fixture", Order: "order", Data: cad.CivilJob{IntakeID: "fixture", Fee: 125, Subject: "Example", Documents: []string{"test.pdf"}}}
	if err := b.save(o); err != nil {
		t.Fatal(err)
	}
	p := squarePayment{ID: "paid", Order: "order", Status: "COMPLETED", Location: "test", Money: squareMoney{1, "USD"}}
	if b.settle(s, p) == nil {
		t.Fatal("underpayment")
	}
	p.Money.Amount = 12500
	for range 2 {
		if err := b.settle(s, p); err != nil {
			t.Fatal(err)
		}
	}
	s.Eng.Read(func(st *cad.State) {
		j := st.Civil.Jobs[b.rows[o.ID].Job]
		if len(st.Civil.Jobs) != 1 || j == nil || j.Commission != 50 || j.Status != "Unassigned" || len(j.Documents) != 1 {
			t.Fatal("queue")
		}
	})
}

func TestProcessPortalCheckout(t *testing.T) {
	_, s, _ := newServer(t)
	s.DataDir = t.TempDir()
	raw, _ := json.Marshal(citationSquareConfig{LocationID: "test", SignatureKey: "test", MerchantID: "merchant", AccessToken: "token"})
	if err := os.WriteFile(filepath.Join(s.DataDir, squareConfigFile), raw, 0600); err != nil {
		t.Fatal(err)
	}
	s.processIntakeRoutes()
	for _, name := range []string{"first", "second"} {
		s.intake.sessions[name] = &civilLogin{Email: name + "@example.test", Until: time.Now().Add(time.Hour)}
	}
	call := func(action, user, id string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		if action == "create" {
			for _, k := range strings.Fields("name phone billing caption court number document subject address city safety") {
				m.WriteField(k, "Fixture")
			}
			for k, v := range map[string]string{"deadline": "2099-05-10", "priority": "Rush", "county": "Clay, MN", "zip": "56560", "agree": "yes"} {
				m.WriteField(k, v)
			}
			f, _ := m.CreateFormFile("papers", "test.pdf")
			io.WriteString(f, "%PDF-1.4 fake %%EOF")
		} else {
			m.WriteField("id", id)
		}
		m.Close()
		req := httptest.NewRequest("POST", "/api/public/process/"+action, &body)
		req.Header.Set("Content-Type", m.FormDataContentType())
		req.Header.Set("X-Process-Session", user)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w
	}
	res := call("create", "first", "")
	var row struct{ ID string }
	if json.Unmarshal(res.Body.Bytes(), &row) != nil || row.ID == "" {
		t.Fatal(res.Body.String())
	}
	if call("detail", "second", row.ID).Code != 404 {
		t.Fatal("cross account")
	}
	s.citationHTTP = &http.Client{Transport: citationTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/v2" + squareLinks:
			raw, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(raw), "19500") || strings.Contains(string(raw), "Fixture") {
				t.Fatal("invalid checkout")
			}
			body = `{"payment_link":{"url":"https://square.link/u/test","order_id":"ord"}}`
		case "/v2/orders/ord":
			body = `{"order":{"id":"ord","state":"COMPLETED","location_id":"test","tenders":[{"id":"pid"}]}}`
		case "/v2/payments/pid":
			body = `{"payment":{"id":"pid","order_id":"ord","location_id":"test","status":"COMPLETED","amount_money":{"amount":19500,"currency":"USD"}}}`
		default:
			t.Fatal(r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	for _, want := range []string{"square.link", "Unassigned", "Unassigned"} {
		w := call("detail", "first", row.ID)
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatal(w.Body.String())
		}
	}
}
