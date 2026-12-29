package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type intakeStore struct {
	sync.Mutex
	dir      string
	sessions map[string]*civilLogin
	rows     map[string]*civilOrder
}
type civilLogin struct {
	Email, Code string
	Until       time.Time
	Tries       int
}
type civilOrder struct {
	ID, Email, Order, URL, Payment, Job string
	Created                             time.Time
	Data                                cad.CivilJob
	Sent                                map[string]bool
}

func (b *intakeStore) save(o *civilOrder) error {
	raw, err := json.Marshal(o)
	if err != nil {
		return err
	}
	p := filepath.Join(b.dir, o.ID, "order.json")
	if err = os.WriteFile(p+".new", raw, 0600); err != nil {
		return err
	}
	if err = os.Rename(p+".new", p); err == nil {
		b.rows[o.ID] = o
	}
	return err
}
func (s *Server) processIntakeRoutes() {
	if s.DataDir == "" || s.isTraining {
		return
	}
	b := &s.intake
	b.dir = filepath.Join(s.DataDir, "civil-intake")
	b.rows = map[string]*civilOrder{}
	b.sessions = map[string]*civilLogin{}
	if os.MkdirAll(b.dir, 0700) != nil {
		return
	}
	dirs, err := os.ReadDir(b.dir)
	if err != nil {
		return
	}
	for _, d := range dirs {
		var o civilOrder
		raw, err := os.ReadFile(filepath.Join(b.dir, d.Name(), "order.json"))
		if err == nil && json.Unmarshal(raw, &o) == nil && o.ID == d.Name() {
			b.rows[o.ID] = &o
		}
	}
	s.mux.HandleFunc("POST /api/public/process/{action}", s.processRequest)
	docs := func(w http.ResponseWriter, r *http.Request, _ *auth.Session, a cad.Actor) {
		var id string
		n, err := strconv.Atoi(r.PathValue("n"))
		s.Eng.Read(func(st *cad.State) {
			j := st.Civil.Jobs[r.PathValue("id")]
			if j != nil && (strings.HasPrefix(r.URL.Path, "/api/civil/manage/") || j.Assigned == a.User) && err == nil && n >= 0 && n < len(j.Documents) {
				id = j.IntakeID
			}
		})
		if id == "" || !squareID(id) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=service-%d.pdf", n+1))
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeFile(w, r, filepath.Join(b.dir, id, strconv.Itoa(n)))
	}
	s.handle("GET /api/civil/manage/{id}/files/{n}", auth.Dispatcher, docs)
	s.handle("GET /api/civil/jobs/{id}/files/{n}", auth.Process, docs)
}
func serviceFee(county, priority, zip string) float64 {
	if !regexp.MustCompile("^[0-9]{5}$").MatchString(zip) {
		return 0
	}
	price := 175.
	if county == "Clay, MN" && strings.HasPrefix(zip, "565") {
		price = 125
	} else if slices.Contains(strings.Split("Adams|Barnes|Benson|Billings|Bottineau|Bowman|Burke|Burleigh|Cass|Cavalier|Dickey|Divide|Dunn|Eddy|Emmons|Foster|Golden Valley|Grand Forks|Grant|Griggs|Hettinger|Kidder|LaMoure|Logan|McHenry|McIntosh|McKenzie|McLean|Mercer|Morton|Mountrail|Nelson|Oliver|Pembina|Pierce|Ramsey|Ransom|Renville|Richland|Rolette|Sargent|Sheridan|Sioux|Slope|Stark|Steele|Stutsman|Towner|Traill|Walsh|Ward|Wells|Williams", "|"), county) && strings.HasPrefix(zip, "58") {
		if county == "Cass" {
			price = 125
		}
	} else {
		return 0
	}
	if priority == "Rush" {
		price += 70
	} else if priority != "Routine" {
		return 0
	}
	return price
}
func (s *Server) processRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	b := &s.intake
	action := r.PathValue("action")
	limit := int64(8192)
	if action == "create" {
		b.Lock()
		login := b.sessions[r.Header.Get("X-Process-Session")]
		valid := login != nil && login.Code == "" && time.Now().Before(login.Until)
		b.Unlock()
		if !valid {
			fail(w, 401, "Sign in again.")
			return
		}
		limit = 16 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		fail(w, 400, "Use a PDF package under 16 MB.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	v := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	token := r.Header.Get("X-Process-Session")
	now := time.Now()
	b.Lock()
	for k, l := range b.sessions {
		if !now.Before(l.Until) {
			delete(b.sessions, k)
		}
	}
	l := b.sessions[token]
	if action == "start" {
		email := strings.ToLower(v("email"))
		addr, err := mail.ParseAddress(email)
		if err != nil || addr.Address != email || len(email) > 254 || s.mailer == nil {
			b.Unlock()
			fail(w, 400, "Check the email address or try again later.")
			return
		}
		count, total := 0, 0
		for _, a := range b.sessions {
			if a.Code != "" {
				total++
			}
			if a.Email == email && a.Code != "" {
				count++
			}
		}
		if total >= 100 || count >= 3 || len(b.sessions) > 2000 {
			b.Unlock()
			fail(w, 429, "Please wait ten minutes before requesting another code.")
			return
		}
		num, err := rand.Int(rand.Reader, big.NewInt(100000000))
		if err != nil {
			b.Unlock()
			fail(w, 503, "Retry later")
			return
		}
		code := fmt.Sprintf("%08d", num)
		key := auth.RandomToken(32)
		b.sessions[key] = &civilLogin{Email: email, Code: code, Until: now.Add(10 * time.Minute)}
		b.Unlock()
		if s.mailer.send(r.Context(), email, "LAS process serving sign-in", "Your sign-in code is "+code+". It expires in ten minutes. Do not share it.") != nil {
			fail(w, 503, "Email unavailable. Try later.")
			return
		}
		writeJSON(w, 200, map[string]string{"token": key})
		return
	}
	if action == "verify" && l != nil && l.Code != "" && l.Tries < 5 {
		l.Tries++
		if l.Code == v("code") {
			delete(b.sessions, token)
			key := auth.RandomToken(32)
			b.sessions[key] = &civilLogin{Email: l.Email, Until: now.Add(8 * time.Hour)}
			b.Unlock()
			writeJSON(w, 200, map[string]string{"token": key})
			return
		}
	}
	if l == nil || l.Code != "" {
		b.Unlock()
		fail(w, 401, "Verify your email to continue.")
		return
	}
	email := l.Email
	if action == "logout" {
		delete(b.sessions, token)
		b.Unlock()
		writeJSON(w, 200, true)
		return
	}
	if action == "create" {
		n := 0
		for _, o := range b.rows {
			if o.Email == email && now.Sub(o.Created) < 24*time.Hour {
				n++
			}
		}
		b.Unlock()
		if n >= 25 {
			fail(w, 429, "Daily submission limit reached.")
			return
		}
		if !s.citationPaymentsReady() {
			fail(w, 503, "Checkout temporarily unavailable.")
			return
		}
		fee := serviceFee(v("county"), v("priority"), v("zip"))
		deadline, err := time.Parse("2006-01-02", v("deadline"))
		if fee == 0 || err != nil || !deadline.After(now.UTC().Add(-6*time.Hour)) || v("agree") != "yes" {
			fail(w, 400, "Check county, ZIP, service level, future deadline and terms.")
			return
		}
		for _, key := range strings.Fields("name phone billing caption court number document subject address city safety") {
			if v(key) == "" {
				fail(w, 400, "Complete the required fields.")
				return
			}
		}
		for _, values := range r.MultipartForm.Value {
			if len(values) != 1 || len(values[0]) > 3000 {
				fail(w, 400, "Check field lengths.")
				return
			}
		}
		files := r.MultipartForm.File["papers"]
		if len(files) == 0 || len(files) > 12 {
			fail(w, 400, "Upload 1–12 PDFs.")
			return
		}
		county := v("county")
		state := "ND"
		if county == "Clay, MN" {
			state = "MN"
		}
		id := auth.RandomToken(18)
		d := cad.CivilJob{IntakeID: id, Fee: fee, Client: strings.Join([]string{v("name"), v("firm"), email, v("phone"), v("billing")}, " · "), Caption: v("caption"), Court: v("court"), Number: v("number"), Document: v("document"), Deadline: v("deadline"), Priority: v("priority"), Subject: v("subject"), DOB: v("dob"), Vehicle: v("vehicle"), Safety: v("safety"), Home: v("address") + ", " + v("city") + ", " + state + " " + v("zip"), Instructions: "County: " + county + "\nHearing: " + v("hearing") + "\nIdentification / contact: " + v("description") + "\n" + v("instructions"), Tasks: "Up to three attempts at one address. Provide signed proof or non-service report."}
		dir := filepath.Join(b.dir, id)
		if os.Mkdir(dir, 0700) != nil {
			fail(w, 503, "Storage unavailable")
			return
		}
		saved := false
		defer func() {
			if !saved {
				os.RemoveAll(dir)
			}
		}()
		for i, file := range files {
			f, err := file.Open()
			if err != nil {
				fail(w, 400, "Unreadable file")
				return
			}
			data, err := io.ReadAll(f)
			f.Close()
			if err != nil || len(file.Filename) > 180 || !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) || bytes.Contains(data, []byte("/Encrypt")) {
				fail(w, 400, "Supply readable, unlocked PDFs.")
				return
			}
			if os.WriteFile(filepath.Join(dir, strconv.Itoa(i)), data, 0600) != nil {
				fail(w, 503, "Upload failed")
				return
			}
			d.Documents = append(d.Documents, file.Filename)
		}
		o := &civilOrder{ID: id, Email: email, Created: now, Data: d}
		b.Lock()
		err = b.save(o)
		b.Unlock()
		if err != nil {
			fail(w, 503, "Unable to save")
			return
		}
		saved = true
		writeJSON(w, 200, map[string]string{"id": id})
		return
	}
	if action == "list" {
		rows := []map[string]string{}
		for _, o := range b.rows {
			if o.Email == email {
				rows = append(rows, map[string]string{"id": o.ID, "caption": o.Data.Caption, "job": o.Job, "date": o.Created.Format(time.RFC3339)})
			}
		}
		b.Unlock()
		writeJSON(w, 200, map[string]any{"email": email, "rows": rows})
		return
	}
	row := b.rows[v("id")]
	if row == nil || row.Email != email {
		b.Unlock()
		fail(w, 404, "Request unavailable")
		return
	}
	o := *row
	b.Unlock()
	if action != "detail" && action != "proof" {
		fail(w, 404, "Unavailable")
		return
	}
	if o.Job == "" {
		if err := s.processCheckout(r.Context(), o); err != nil {
			fail(w, 503, "Square could not confirm checkout. Refresh this request before paying.")
			return
		}
		b.Lock()
		o = *b.rows[o.ID]
		b.Unlock()
	}
	status := "Awaiting payment"
	attempts := []string{}
	proof := false
	var j cad.CivilJob
	s.Eng.Read(func(st *cad.State) {
		if p := st.Civil.Jobs[o.Job]; p != nil && p.IntakeID == o.ID {
			status = p.Status
			j = *p
			j.History = nil
			for _, x := range p.History {
				if x.Kind == "Attempt" {
					attempts = append(attempts, x.At.UTC().Format(time.RFC3339)+" · "+x.Result)
					x.Note = ""
					x.Photo = ""
					x.GPS = nil
					j.History = append(j.History, x)
				}
				if x.Kind == "Signature" {
					proof = true
					j.History = append(j.History, x)
				}
			}
		}
	})
	if action == "proof" {
		if !proof && status != "Returned" {
			fail(w, 404, "Report unavailable")
			return
		}
		data, _, err := clientCivilPDF(j)
		if err != nil {
			fail(w, 503, "Report unavailable")
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Write(data)
		return
	}
	if o.Job != "" {
		o.URL = ""
	}
	writeJSON(w, 200, map[string]any{"job": o.Job, "status": status, "url": o.URL, "data": o.Data, "attempts": attempts, "proof": proof || status == "Returned"})
}

func (s *Server) processCheckout(ctx context.Context, o civilOrder) error {
	cfg := s.citationSquareConfig()
	invalid := errors.New("invalid checkout")
	if !s.citationPaymentsReady() {
		return invalid
	}
	if o.Order != "" {
		var resp struct {
			Order struct {
				ID, State string
				Location  string `json:"location_id"`
				Tenders   []struct{ ID string }
			}
		}
		if err := s.squareRequest(ctx, cfg, "GET", "/orders/"+o.Order, nil, &resp); err != nil {
			return err
		}
		order := resp.Order
		if order.ID != o.Order || order.Location != cfg.LocationID {
			return invalid
		}
		if order.State == "OPEN" && len(order.Tenders) == 0 {
			return nil
		}
		if order.State != "COMPLETED" || len(order.Tenders) != 1 || !squareID(order.Tenders[0].ID) {
			return invalid
		}
		pid := order.Tenders[0].ID
		var result struct{ Payment squarePayment }
		if err := s.squareRequest(ctx, cfg, "GET", "/payments/"+pid, nil, &result); err != nil || result.Payment.ID != pid || result.Payment.Order != o.Order {
			return invalid
		}
		return s.intake.settle(s, result.Payment)
	}
	in := map[string]any{"idempotency_key": "civil-" + o.ID, "quick_pay": map[string]any{"name": "LAS process service " + o.ID, "price_money": squareMoney{int64(o.Data.Fee * 100), "USD"}, "location_id": cfg.LocationID}, "checkout_options": map[string]any{"redirect_url": "https://portal.lakesareasecurity.com/process/" + o.ID, "allow_tipping": false}}
	var resp struct {
		Link struct {
			URL   string
			Order string `json:"order_id"`
		} `json:"payment_link"`
	}
	if err := s.squareRequest(ctx, cfg, "POST", squareLinks, in, &resp); err != nil {
		return err
	}
	if !squareID(resp.Link.Order) || !validSquareCheckout(resp.Link.URL) {
		return invalid
	}
	b := &s.intake
	b.Lock()
	defer b.Unlock()
	if b.rows[o.ID].Order != "" {
		return nil
	}
	o.Order = resp.Link.Order
	o.URL = resp.Link.URL
	return b.save(&o)
}
func (b *intakeStore) settle(s *Server, p squarePayment) error {
	if p.Order == "" {
		return nil
	}
	b.Lock()
	defer b.Unlock()
	for _, row := range b.rows {
		if row.Order != p.Order {
			continue
		}
		if !squareID(p.ID) || p.Location != s.citationSquareConfig().LocationID || p.Status != "COMPLETED" || p.Money.Currency != "USD" || p.Money.Amount != int64(row.Data.Fee*100) {
			return errors.New("payment mismatch")
		}
		if row.Job != "" {
			return nil
		}
		o := *row
		id, err := s.Eng.QueuePaidCivil(o.Data)
		if err != nil {
			return err
		}
		o.Job = id
		o.Payment = p.ID
		o.URL = ""
		return b.save(&o)
	}
	return nil
}
func (s *Server) processNotices(stop <-chan struct{}) {
	b := &s.intake
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		if s.mailer == nil || s.Auth == nil {
			continue
		}
		for _, u := range s.Auth.List() {
			if !u.Notify || u.Disabled || u.Demo || u.Email == "" || !auth.AtLeast(u.Role, auth.Supervisor) {
				continue
			}
			b.Lock()
			var pending []civilOrder
			for _, o := range b.rows {
				if o.Job != "" && !o.Sent[u.Email] {
					pending = append(pending, *o)
				}
			}
			b.Unlock()
			for _, o := range pending {
				assigned := true
				s.Eng.Read(func(st *cad.State) {
					if j := st.Civil.Jobs[o.Job]; j != nil {
						assigned = j.Assigned != ""
					}
				})
				if !assigned {
					ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
					err := s.mailer.sendOnce(ctx, u.Email, "Paid process service ready for assignment · "+o.Job, "Assign "+o.Job+" in Civil Service. "+o.Data.Priority+" service. Serve by "+o.Data.Deadline+".\nhttps://cad.lakesareasecurity.com/", "", "", fmt.Sprintf("civil-%s-%x", o.ID, sha256.Sum256([]byte(u.Email))))
					cancel()
					if err != nil {
						continue
					}
				}
				b.Lock()
				updated := *b.rows[o.ID]
				updated.Sent = maps.Clone(updated.Sent)
				if updated.Sent == nil {
					updated.Sent = map[string]bool{}
				}
				updated.Sent[u.Email] = true
				b.save(&updated)
				b.Unlock()
			}
		}
	}
}
