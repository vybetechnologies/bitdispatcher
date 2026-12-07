package cad

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/ledger"
	"strings"
	"time"
)

const EvCitation = "las.citation.saved"

type CitationViolation struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	AmountCents int64  `json:"amountCents"`
}
type CitationSubject struct {
	Name    string `json:"name"`
	DOB     string `json:"dob,omitempty"`
	Address string `json:"address,omitempty"`
	DL      string `json:"dl,omitempty"`
	DLState string `json:"dlState,omitempty"`
}
type Citation struct {
	Number           string              `json:"number"`
	Version          int                 `json:"version"`
	Status           string              `json:"status"`
	Agency           string              `json:"agency,omitempty"`
	PersonID         string              `json:"personId"`
	Subject          CitationSubject     `json:"subject"`
	Authority        string              `json:"authority"`
	AuthorityRef     string              `json:"authorityRef"`
	Issuer           string              `json:"issuer"`
	Officer          string              `json:"officer"`
	Badge            string              `json:"badge,omitempty"`
	Unit             string              `json:"unit,omitempty"`
	Incident         string              `json:"incident,omitempty"`
	Occurred         string              `json:"occurred"`
	Location         string              `json:"location"`
	Plate            string              `json:"plate,omitempty"`
	PlateState       string              `json:"plateState,omitempty"`
	Violations       []CitationViolation `json:"violations"`
	Fine             bool                `json:"fine"`
	AmountCents      int64               `json:"amountCents"`
	Due              string              `json:"due,omitempty"`
	Notes            string              `json:"notes,omitempty"`
	AccessCode       string              `json:"accessCode,omitempty"`
	Created          time.Time           `json:"created"`
	Updated          time.Time           `json:"updated"`
	Issued           time.Time           `json:"issued,omitempty"`
	VoidReason       string              `json:"voidReason,omitempty"`
	CheckoutID       string              `json:"checkoutId,omitempty"`
	CheckoutURL      string              `json:"checkoutUrl,omitempty"`
	CheckoutExpires  int64               `json:"checkoutExpires,omitempty"`
	PaymentID        string              `json:"paymentId,omitempty"`
	PaymentEvent     string              `json:"paymentEvent,omitempty"`
	PaidAt           time.Time           `json:"paidAt,omitempty"`
	PaymentAfterVoid bool                `json:"paymentAfterVoid,omitempty"`
}

func CitationAuthority(v string) bool {
	return v == "las-property" || v == "client-authorized" || v == "government-delegation"
}
func (e *Engine) SaveCitation(a Actor, c Citation) (Citation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if a.Role != "field" && a.Role != "dispatcher" && a.Role != "supervisor" && a.Role != "admin" {
		return c, fmt.Errorf("citation writer access required")
	}
	if !CitationAuthority(c.Authority) {
		return c, fmt.Errorf("select the citation authority before completing the form")
	}
	if strings.TrimSpace(c.AuthorityRef) == "" || strings.TrimSpace(c.Location) == "" || len(c.Violations) == 0 || len(c.Violations) > 10 {
		return c, fmt.Errorf("authority reference, location and 1–10 violations are required")
	}
	for _, s := range []string{c.AuthorityRef, c.Location, c.Notes, c.Badge, c.Plate, c.PlateState} {
		if len(s) > 1000 {
			return c, fmt.Errorf("citation field is too long")
		}
	}
	if _, err := time.Parse(time.RFC3339, c.Occurred); err != nil {
		return c, fmt.Errorf("choose a valid violation date and time")
	}
	if c.Due != "" {
		if _, err := time.Parse("2006-01-02", c.Due); err != nil {
			return c, fmt.Errorf("invalid due date")
		}
	}
	if err := e.validateCitationOffenses(c); err != nil {
		return c, err
	}
	amount := int64(0)
	for _, v := range c.Violations {
		if strings.TrimSpace(v.Code) == "" || strings.TrimSpace(v.Description) == "" || len(v.Code) > 80 || len(v.Description) > 600 || v.AmountCents < 0 || v.AmountCents > 9999999 {
			return c, fmt.Errorf("each violation needs a code, description and valid amount")
		}
		if !c.Fine && v.AmountCents != 0 {
			return c, fmt.Errorf("no-fine citations must have zero charges")
		}
		amount += v.AmountCents
	}
	if c.Fine && amount < 50 {
		return c, fmt.Errorf("a fine must total at least $0.50")
	}
	if amount > 9999999 {
		return c, fmt.Errorf("citation amount exceeds the supported limit")
	}
	p, ok := e.st.LASRecords[c.PersonID]
	if !ok || p.Kind != "person" || p.Archived {
		return c, fmt.Errorf("choose an existing active person record")
	}
	if p.Agency != "" && p.Agency != c.Agency {
		return c, fmt.Errorf("person and citation must share agency scope")
	}
	if c.Incident != "" {
		in := e.st.Incidents[c.Incident]
		if in == nil || (in.Agency != "" && in.Agency != c.Agency) {
			return c, fmt.Errorf("incident is not in this agency")
		}
	}
	now := e.now()
	old := e.st.Citations[c.Number]
	if c.Number != "" {
		if old == nil || old.Version != c.Version || old.Status != "draft" {
			return c, fmt.Errorf("citation changed or was already issued; reload it")
		}
		if a.Role != "admin" && old.Issuer != a.User {
			return c, fmt.Errorf("only the issuing officer can edit this draft")
		}
		if old.Agency != c.Agency {
			return c, fmt.Errorf("citation agency cannot change")
		}
		c.Created = old.Created
		c.Issuer = old.Issuer
		c.Officer = old.Officer
		c.Unit = old.Unit
		c.Version++
	} else {
		c.Number = fmt.Sprintf("LAS-%s-%06d", now.Format("2006"), e.st.Seq+1)
		c.Created = now
		c.Issuer = a.User
		c.Version = 1
	}
	person := LASRecordPerson(p)
	c.Subject = CitationSubject{Name: person.Name, DOB: person.DOB, Address: person.Address, DL: person.DL, DLState: person.DLState}
	if !c.Fine {
		c.Due = ""
	}
	c.Status = "draft"
	c.AmountCents = amount
	c.Updated = now
	c.AccessCode = ""
	c.Issued = time.Time{}
	c.VoidReason = ""
	c.CheckoutID = ""
	c.CheckoutURL = ""
	c.CheckoutExpires = 0
	c.PaymentID = ""
	c.PaymentEvent = ""
	c.PaidAt = time.Time{}
	c.PaymentAfterVoid = false
	_, err := e.write(a, EvCitation, refs{}, c)
	return c, err
}
func (e *Engine) IssueCitation(a Actor, n string, version int) (Citation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if a.Role != "field" && a.Role != "dispatcher" && a.Role != "supervisor" && a.Role != "admin" {
		return Citation{}, fmt.Errorf("citation writer access required")
	}
	old := e.st.Citations[n]
	if old == nil || old.Version != version || old.Status != "draft" {
		return Citation{}, fmt.Errorf("reload this draft before issuing")
	}
	if a.Role != "admin" && old.Issuer != a.User {
		return Citation{}, fmt.Errorf("only the issuing officer may issue this draft")
	}
	if err := e.validateCitationOffenses(*old); err != nil {
		return Citation{}, err
	}
	c := *old
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return c, err
	}
	c.AccessCode = strings.ToUpper(hex.EncodeToString(b))
	c.Status = "issued"
	c.Issued = e.now()
	c.Updated = e.now()
	c.Version++
	_, err := e.write(a, EvCitation, refs{}, c)
	return c, err
}

func (e *Engine) ClearCitationCheckout(a Actor, n string, version int, id string) (Citation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	old := e.st.Citations[n]
	if (a.Role != "admin" && a.Role != "supervisor") || old == nil || old.Version != version || old.CheckoutID != id || old.PaymentID != "" || old.Status != "issued" {
		return Citation{}, fmt.Errorf("citation checkout changed; reload")
	}
	c := *old
	c.CheckoutID = ""
	c.CheckoutURL = ""
	c.CheckoutExpires = 0
	c.Version++
	c.Updated = e.now()
	_, err := e.write(a, EvCitation, refs{}, c)
	return c, err
}
func (e *Engine) VoidCitation(a Actor, n string, version int, reason string) (Citation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	old := e.st.Citations[n]
	if old == nil || old.Version != version || old.Status != "issued" || old.PaymentID != "" {
		return Citation{}, fmt.Errorf("only an unpaid issued citation may be voided")
	}
	if a.Role != "admin" && a.Role != "supervisor" {
		return Citation{}, fmt.Errorf("supervisor access required")
	}
	if strings.TrimSpace(reason) == "" || len(reason) > 600 {
		return Citation{}, fmt.Errorf("provide the void reason")
	}
	if old.CheckoutID != "" {
		return Citation{}, fmt.Errorf("a checkout has been created; expire it before voiding")
	}
	c := *old
	c.Status = "void"
	c.VoidReason = reason
	c.Version++
	c.Updated = e.now()
	_, err := e.write(a, EvCitation, refs{}, c)
	return c, err
}
func (e *Engine) SetCitationCheckout(n, id, url string, expires int64, version int) (Citation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	old := e.st.Citations[n]
	if old == nil || old.Version != version || old.Status != "issued" || !old.Fine || old.PaymentID != "" {
		return Citation{}, fmt.Errorf("citation is no longer payable")
	}
	c := *old
	c.CheckoutID = id
	c.CheckoutURL = url
	c.CheckoutExpires = expires
	c.Version++
	c.Updated = e.now()
	_, err := e.write(SystemActor, EvCitation, refs{}, c)
	return c, err
}
func (e *Engine) SettleCitation(n, session, payment, event string, amount int64, currency string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	old := e.st.Citations[n]
	if old == nil || old.CheckoutID != session || !old.Fine || old.AmountCents != amount || currency != "usd" || payment == "" || event == "" {
		return fmt.Errorf("payment does not match the citation checkout")
	}
	if old.PaymentID != "" {
		if old.PaymentID == payment {
			return nil
		}
		return fmt.Errorf("citation already has another payment")
	}
	c := *old
	c.PaymentID = payment
	c.PaymentEvent = event
	c.PaidAt = e.now()
	c.PaymentAfterVoid = c.Status == "void"
	if !c.PaymentAfterVoid {
		c.Status = "paid"
	}
	c.Version++
	c.Updated = e.now()
	_, err := e.write(SystemActor, EvCitation, refs{}, c)
	return err
}
func (s *State) applyCitation(ev ledger.Event) error {
	c, err := decode[Citation](ev)
	if err != nil {
		return err
	}
	if s.Citations == nil {
		s.Citations = map[string]*Citation{}
	}
	s.Citations[c.Number] = &c
	return nil
}
