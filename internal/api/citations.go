package api

import (
	"crypto/subtle"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"github.com/biodream-llc/bitdispatcher/internal/paging"
	"net/http"
	"net/mail"
	"sort"
	"strings"
	"time"
)

const citationPortal = "https://citations.lakesareasecurity.com"

func (s *Server) citationAgency(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) (string, bool) {
	if !writer(w, se) {
		return "", false
	}
	if se.Role == auth.Field {
		unit, ok := s.mdtUnit(w, r, se)
		if !ok {
			return "", false
		}
		agency := ""
		s.Eng.Read(func(st *cad.State) {
			if u := st.Units[unit]; u != nil {
				agency = u.Agency
			}
		})
		return agency, true
	}
	return a.Agency, true
}
func (s *Server) citationVisible(c *cad.Citation, se *auth.Session, agency string) bool {
	return c != nil && (se.Role == auth.Admin || c.Agency == "" || c.Agency == agency)
}
func citationPersonVisible(st *cad.State, id string, se *auth.Session, agency string) bool {
	if se.Role != auth.Field {
		return true
	}
	r, ok := st.LASRecords[id]
	if !ok || r.Kind != "person" || r.Restricted || r.Archived || (r.Agency != "" && r.Agency != agency) {
		return false
	}
	p := cad.LASRecordPerson(r)
	return !lookupMinor(p.DOB, p.ApproxAge, time.Now())
}
func (s *Server) citationAccessible(c *cad.Citation, se *auth.Session, agency string) bool {
	if !s.citationVisible(c, se, agency) {
		return false
	}
	allowed := false
	s.Eng.Read(func(st *cad.State) { allowed = citationPersonVisible(st, c.PersonID, se, agency) })
	return allowed
}
func (s *Server) citationCopy(n string) *cad.Citation {
	var c *cad.Citation
	s.Eng.Read(func(st *cad.State) {
		if v := st.Citations[n]; v != nil {
			x := *v
			c = &x
		}
	})
	return c
}
func (s *Server) citationRoutes() {
	s.citationOffenseRoutes()
	s.citationConfigurationRoutes()
	s.citationPaymentRoutes()
	s.handle("GET /api/citations/meta", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		if _, ok := s.citationAgency(w, r, se, a); !ok {
			return
		}
		email := s.mailer != nil && !s.isTraining
		for _, g := range s.pagingConfig().Gateways {
			if g.Kind == paging.Email {
				email = true
			}
		}
		writeJSON(w, 200, map[string]any{"portal": citationPortal, "paymentsReady": s.citationPaymentsReady(), "emailReady": email, "canConfigure": se.Role == auth.Admin, "canVoid": auth.AtLeast(se.Role, auth.Supervisor), "testMode": !citationStripeLive(s.citationStripeConfig().SecretKey)})
	})
	s.handle("GET /api/citations/people", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		agency, ok := s.citationAgency(w, r, se, a)
		if !ok {
			return
		}
		q := lookupName(r.URL.Query().Get("q"))
		items := []map[string]string{}
		if len(q) < 2 {
			writeJSON(w, 200, map[string]any{"items": items})
			return
		}
		s.Eng.Read(func(st *cad.State) {
			for _, p := range st.LASRecords {
				if p.Kind != "person" || p.Archived || !citationPersonVisible(st, p.ID, se, agency) || (se.Role != auth.Admin && p.Agency != "" && p.Agency != agency) {
					continue
				}
				person := cad.LASRecordPerson(p)
				if !strings.Contains(lookupName(p.ID), q) && !lookupNameMatches(q, person) {
					continue
				}
				items = append(items, map[string]string{"id": p.ID, "name": p.Name, "dob": p.DOB})
				if len(items) >= 50 {
					break
				}
			}
		})
		writeJSON(w, 200, map[string]any{"items": items})
	})
	s.handle("GET /api/citations", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		agency, ok := s.citationAgency(w, r, se, a)
		if !ok {
			return
		}
		items := []cad.Citation{}
		q := lookupName(r.URL.Query().Get("q"))
		person := r.URL.Query().Get("person")
		s.Eng.Read(func(st *cad.State) {
			for _, c := range st.Citations {
				if !s.citationVisible(c, se, agency) || !citationPersonVisible(st, c.PersonID, se, agency) || person != "" && c.PersonID != person || c.Status == "draft" && c.Issuer != a.User && se.Role != auth.Admin {
					continue
				}
				if person != "" && c.Status == "draft" {
					continue
				}
				if q != "" && !strings.Contains(lookupName(c.Number+" "+c.Subject.Name+" "+c.Plate), q) {
					continue
				}
				items = append(items, *c)
			}
		})
		sort.Slice(items, func(i, j int) bool { return items[i].Updated.After(items[j].Updated) })
		more := len(items) > 250
		if more {
			items = items[:250]
		}
		writeJSON(w, 200, map[string]any{"items": items, "more": more})
	})
	s.handle("POST /api/citations", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		agency, ok := s.citationAgency(w, r, se, a)
		if !ok {
			return
		}
		var c cad.Citation
		if !readJSON(w, r, &c) {
			return
		}
		if c.Number != "" && !s.citationAccessible(s.citationCopy(c.Number), se, agency) {
			fail(w, 404, "citation not found")
			return
		}
		c.Agency = agency
		if se.Role == auth.Field {
			allowed := false
			s.Eng.Read(func(st *cad.State) { allowed = citationPersonVisible(st, c.PersonID, se, agency) })
			if !allowed {
				fail(w, 404, "person record not available")
				return
			}
		}
		if se.Role == auth.Admin && c.PersonID != "" {
			s.Eng.Read(func(st *cad.State) {
				if p, ok := st.LASRecords[c.PersonID]; ok && p.Agency != "" {
					c.Agency = p.Agency
				}
			})
		}
		c.Officer = firstNonEmptyStr(se.Name, a.User)
		if se.Role == auth.Field {
			c.Unit = se.MDTUnit
			if c.Incident != "" {
				assigned := ""
				s.Eng.Read(func(st *cad.State) {
					if u := st.Units[se.MDTUnit]; u != nil {
						assigned = u.Incident
					}
				})
				if assigned != c.Incident {
					fail(w, 403, "choose your assigned incident or leave the incident blank")
					return
				}
			}
		}
		saved, err := s.Eng.SaveCitation(a, c)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		writeJSON(w, 200, saved)
	})
	s.handle("POST /api/citations/{n}/issue", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		agency, ok := s.citationAgency(w, r, se, a)
		if !ok {
			return
		}
		n := r.PathValue("n")
		if !s.citationAccessible(s.citationCopy(n), se, agency) {
			fail(w, 404, "citation not found")
			return
		}
		var b struct {
			Version int `json:"version"`
		}
		if !readJSON(w, r, &b) {
			return
		}
		c, err := s.Eng.IssueCitation(a, n, b.Version)
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, c)
	})
	s.handle("POST /api/citations/{n}/void", auth.Supervisor, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		agency, ok := s.citationAgency(w, r, se, a)
		if !ok {
			return
		}
		n := r.PathValue("n")
		if !s.citationAccessible(s.citationCopy(n), se, agency) {
			fail(w, 404, "citation not found")
			return
		}
		var b struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if !readJSON(w, r, &b) {
			return
		}
		c, err := s.voidCitation(r.Context(), a, n, b.Version, b.Reason)
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, c)
	})
	s.handle("GET /api/citations/{n}/print", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		agency, ok := s.citationAgency(w, r, se, a)
		if !ok {
			return
		}
		c := s.citationCopy(r.PathValue("n"))
		if !s.citationAccessible(c, se, agency) || c.Status == "draft" && c.Issuer != a.User && se.Role != auth.Admin {
			fail(w, 404, "citation not found")
			return
		}
		s.printCitation(w, c)
	})
	s.handle("POST /api/citations/{n}/email", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		agency, ok := s.citationAgency(w, r, se, a)
		if !ok {
			return
		}
		c := s.citationCopy(r.PathValue("n"))
		if !s.citationAccessible(c, se, agency) || c.Status == "draft" {
			fail(w, 404, "issued citation not found")
			return
		}
		if s.isTraining {
			fail(w, 409, "email is disabled in training")
			return
		}
		var b struct {
			To string `json:"to"`
		}
		if !readJSON(w, r, &b) {
			return
		}
		address, err := mail.ParseAddress(b.To)
		if err != nil || strings.ContainsAny(b.To, "\r\n") {
			fail(w, 422, "enter a valid recipient email")
			return
		}
		var gateway *paging.Gateway
		for _, g := range s.pagingConfig().Gateways {
			if g.Kind == paging.Email {
				x := g
				gateway = &x
				break
			}
		}
		if gateway == nil && s.mailer == nil {
			fail(w, 503, "configure an email gateway in Admin → Integrations first")
			return
		}
		body := citationText(c)
		success := false
		if s.mailer != nil {
			success = s.mailer.send(r.Context(), address.Address, "Lakes Area Security citation "+c.Number, body) == nil
		} else {
			results := s.pageSender().Send(r.Context(), *gateway, paging.Page{ID: c.Number, Subject: "Lakes Area Security citation " + c.Number, Text: body, At: time.Now()}, []paging.Recipient{{Email: address.Address}})
			success = len(results) == 1 && results[0].OK
		}
		s.Eng.Record(a, cad.EvRecordsViewed, map[string]any{"kind": "citation-email", "citation": c.Number, "recipient": paging.Mask(address.Address), "sent": success})
		if !success {
			fail(w, 502, "email delivery failed; retry or print a copy")
			return
		}
		writeJSON(w, 200, map[string]bool{"sent": true})
	})
	s.mux.HandleFunc("POST /api/public/citations/lookup", func(w http.ResponseWriter, r *http.Request) {
		if !s.citationPublicAllowed(w, r) {
			return
		}
		c := s.lookupPublicCitation(w, r)
		if c == nil {
			return
		}
		writeJSON(w, 200, map[string]any{"citation": publicCitation(c), "paymentsReady": s.citationPaymentsReady()})
	})
}
func citationText(c *cad.Citation) string {
	b := fmt.Sprintf("LAKES AREA SECURITY\nCITATION %s\nAuthority: %s\nAuthority reference: %s\nSubject: %s\nOfficer: %s (%s)\nOccurred: %s\nLocation: %s\nStatus: %s\n", c.Number, citationAuthorityTitle(c.Authority), c.AuthorityRef, c.Subject.Name, c.Officer, c.Badge, c.Occurred, c.Location, c.Status)
	for _, v := range c.Violations {
		b += fmt.Sprintf("\n%s - %s — $%.2f", v.Code, v.Description, float64(v.AmountCents)/100)
	}
	if c.Fine {
		b += fmt.Sprintf("\nTotal: $%.2f\nDue: %s", float64(c.AmountCents)/100, c.Due)
	} else {
		b += "\nNo fine assessed."
	}
	return b + "\n\nLookup, print or pay: " + citationPortal + "\nCitation number: " + c.Number + "\nAccess code: " + c.AccessCode + "\nFor questions or a disputed citation, contact Lakes Area Security.\n"
}
func publicCitation(c *cad.Citation) map[string]any {
	return map[string]any{"number": c.Number, "status": c.Status, "name": c.Subject.Name, "authority": c.Authority, "authorityRef": c.AuthorityRef, "occurred": c.Occurred, "location": c.Location, "plate": c.Plate, "plateState": c.PlateState, "violations": c.Violations, "fine": c.Fine, "amountCents": c.AmountCents, "due": c.Due, "issued": c.Issued, "paidAt": c.PaidAt, "officer": c.Officer, "badge": c.Badge}
}
func (s *Server) lookupPublicCitation(w http.ResponseWriter, r *http.Request) *cad.Citation {
	var q struct {
		Number string `json:"number"`
		Code   string `json:"code"`
	}
	if !readJSON(w, r, &q) {
		return nil
	}
	if len(q.Number) > 64 || len(q.Code) > 80 {
		fail(w, 404, "citation not found; check the number and access code")
		return nil
	}
	c := s.citationCopy(strings.ToUpper(strings.TrimSpace(q.Number)))
	code := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(q.Code, " ", ""), "-", ""))
	if c == nil || c.Status == "draft" || len(c.AccessCode) == 0 || subtle.ConstantTimeCompare([]byte(c.AccessCode), []byte(code)) != 1 {
		fail(w, 404, "citation not found; check the number and access code")
		return nil
	}
	return c
}
