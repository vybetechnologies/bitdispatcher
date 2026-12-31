package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const skipBase = "https://skipmatch.com/api/v1"
const lookupUnavailable = "Contact search unavailable. No new match confirmed."

type lookupAddress struct{ Street, City, Region, ZIP string }
type skipOwner struct{ FirstName, LastName, MailingAddress, MailingCity, MailingState, MailingZip string }
type skipClient struct {
	http *http.Client
	key  string
}

func (c skipClient) request(ctx context.Context, path string, body []byte, id string, out any) error {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, skipBase+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("User-Agent", "LAS-CAD/1.0")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", id)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}
func (c skipClient) search(ctx context.Context, owner skipOwner, key string) ([]byte, error) {
	var credit struct {
		Available int `json:"available_cents"`
		Price     int `json:"single_search_cents"`
	}
	if c.request(ctx, "/credit", nil, "", &credit) != nil || credit.Price <= 0 || credit.Price > 10 || credit.Available < credit.Price {
		return nil, fmt.Errorf("credit unavailable")
	}
	data, _ := json.Marshal(map[string]any{"record": owner, "max_charge_cents": 10, "plus": false})
	var order struct {
		ID string `json:"order_id"`
	}
	if c.request(ctx, "/searches", data, key, &order) != nil || !centralID.MatchString(order.ID) {
		return nil, fmt.Errorf("order unavailable")
	}
	path := "/orders/" + order.ID
	for {
		var state struct {
			ID     string `json:"order_id"`
			Status string
			Hits   int `json:"hit_count"`
			Rows   int `json:"row_count"`
		}
		if c.request(ctx, path, nil, "", &state) != nil || state.ID != order.ID {
			return nil, fmt.Errorf("order status")
		}
		if state.Status == "delivered" {
			if state.Rows != 1 {
				return nil, fmt.Errorf("invalid result size")
			}
			if state.Hits == 0 {
				return nil, nil
			}
			if state.Hits != 1 {
				return nil, fmt.Errorf("ambiguous response")
			}
			break
		}
		if state.Status != "processing" && state.Status != "queued" {
			return nil, fmt.Errorf("order stopped")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	var link struct{ URL string }
	if err := c.request(ctx, path+"/download", nil, "", &link); err != nil {
		return nil, err
	}
	u, err := url.Parse(link.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return nil, fmt.Errorf("download URL")
	}
	host := u.Hostname()
	if host != "skipmatch.com" && !strings.HasSuffix(host, ".skipmatch.com") && !strings.HasSuffix(host, ".amazonaws.com") && !strings.HasSuffix(host, ".r2.cloudflarestorage.com") && !strings.HasSuffix(host, ".supabase.co") && host != "storage.googleapis.com" {
		return nil, fmt.Errorf("unknown storage")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", link.URL, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("result unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if len(b) >= 1<<20 {
		return nil, fmt.Errorf("result too large")
	}
	return b, err
}
func skipPerson(data []byte, o skipOwner) (cad.Person, bool) {
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte{239, 187, 191}))).ReadAll()
	if err != nil || len(rows) != 2 {
		return cad.Person{}, false
	}
	fields := map[string]string{}
	for i, key := range rows[0] {
		fields[lookupID(key)] = strings.TrimSpace(rows[1][i])
	}
	for key, value := range map[string]string{"FIRSTNAME": o.FirstName, "LASTNAME": o.LastName, "MAILINGADDRESS": o.MailingAddress, "MAILINGZIP": o.MailingZip} {
		if v := fields[key]; v != "" && lookupID(v) != lookupID(value) {
			return cad.Person{}, false
		}
	}
	p := cad.Person{First: o.FirstName, Last: o.LastName, Role: "subject", LocKind: "unknown", Address: o.MailingAddress + ", " + o.MailingCity + ", " + o.MailingState + " " + o.MailingZip}
	notes := []string{"Possible contact match. Name and address supplied at search. Verify identity and contact details."}
	for i := 1; i <= 10; i++ {
		field := fmt.Sprintf("PHONE%d", i)
		if v := fields[field]; regexp.MustCompile("^[+() 0-9.-]{10,24}$").MatchString(v) && len(lookupID(v)) >= 10 {
			kind := "other"
			if strings.EqualFold(fields[field+"TYPE"], "mobile") {
				kind = "mobile"
			}
			p.Phones = append(p.Phones, cad.PersonPhone{Number: v, Type: kind, Source: "records"})
		}
		if v := fields[fmt.Sprintf("EMAIL%d", i)]; v != "" && len(v) < 255 {
			if e, err := mail.ParseAddress(v); err == nil && e.Address == v {
				notes = append(notes, "Reported email: "+v)
			}
		}
	}
	p.Notes = strings.Join(notes, "\n")
	return p, (len(p.Phones) > 0 || len(notes) > 1) && cad.NormalizeLASPerson(&p) == nil
}
func (s *Server) skipFallback(ctx context.Context, a cad.Actor, name, dob, agency string, addr lookupAddress, authorized func(*cad.State) bool) ([]cad.LASRecord, string) {
	if !s.LAS || lookupMinor(dob, "", s.Eng.Now()) {
		return nil, ""
	}
	nameParts, err := enformionRequest(name, "")
	if err != nil {
		return nil, "Enter a full first and last name and mailing address to expand this search."
	}
	o := skipOwner{nameParts["FirstName"].(string), nameParts["LastName"].(string), strings.TrimSpace(addr.Street), strings.TrimSpace(addr.City), strings.ToUpper(strings.TrimSpace(addr.Region)), strings.TrimSpace(addr.ZIP)}
	if len(o.MailingAddress) < 3 || len(o.MailingAddress) > 150 || len(o.MailingCity) < 2 || len(o.MailingCity) > 80 || !regexp.MustCompile("^[A-Z]{2}$").MatchString(o.MailingState) || !regexp.MustCompile("^[0-9]{5}(-[0-9]{4})?$").MatchString(o.MailingZip) {
		return nil, "Add the complete mailing address to expand this search."
	}
	b, _ := json.Marshal(o)
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(bytes.ToUpper(b)))
	s.enformionMu.Lock()
	defer s.enformionMu.Unlock()
	var existing []cad.LASRecord
	allowed := false
	s.Eng.Read(func(st *cad.State) {
		allowed = authorized(st)
		if !allowed {
			return
		}
		for _, v := range st.LASRecords {
			if v.Kind != "person" || v.Agency != "" && !strings.EqualFold(v.Agency, agency) {
				continue
			}
			if v.Source == "Skipmatch" && v.ExternalID == fingerprint {
				if v.Restricted || v.Archived {
					allowed = false
					return
				}
				existing = append(existing, v)
			}
		}
	})
	if !allowed || ctx.Err() != nil {
		return nil, ""
	}
	if len(existing) > 0 {
		return existing, "Possible contact match. Verify identity."
	}
	key := os.Getenv("LAS_SKIPMATCH_KEY")
	if key == "" {
		return nil, lookupUnavailable
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if s.skipTransport != nil {
		client.Transport = s.skipTransport
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if s.Eng.Record(a, cad.EvSearched, map[string]any{"kind": "person-contact", "queryHash": fingerprint}) != nil {
		return nil, lookupUnavailable
	}
	data, err := (skipClient{client, key}).search(ctx, o, "las-"+fingerprint+"-"+time.Now().UTC().Format("20060102"))
	if err != nil {
		return nil, lookupUnavailable
	}
	if len(data) == 0 {
		return nil, "No additional contact matches."
	}
	p, ok := skipPerson(data, o)
	if !ok {
		return nil, lookupUnavailable
	}
	s.Eng.Read(func(st *cad.State) { allowed = authorized(st) })
	if !allowed || ctx.Err() != nil {
		return nil, "Search access changed."
	}
	r := cad.LASRecord{Kind: "person", Name: p.Name, Person: &p, Agency: agency, Source: "Skipmatch", ExternalID: fingerprint}
	saved, _, err := s.Eng.ImportSkipPerson(a, r)
	if err != nil {
		return nil, lookupUnavailable
	}
	return saved, "Possible contact match. Date of birth has not been verified."
}
