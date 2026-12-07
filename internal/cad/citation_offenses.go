package cad

import (
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/ledger"
	"strings"
)

const EvCitationOffense = "las.citation.offense.saved"

// Catalog entries are retained when disabled so issued citations keep their history.
type CitationOffense struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	Authority   string `json:"authority"`
	AmountCents int64  `json:"amountCents"`
	Active      bool   `json:"active"`
	Version     int    `json:"version"`
}

func (e *Engine) SaveCitationOffense(a Actor, o CitationOffense) (CitationOffense, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if a.Role != "admin" {
		return o, fmt.Errorf("only administrators may manage citation offenses")
	}
	o.Code = strings.ToUpper(strings.TrimSpace(o.Code))
	o.Description = strings.TrimSpace(o.Description)
	if o.Code == "" || len(o.Code) > 80 || o.Description == "" || len(o.Description) > 600 || !CitationAuthority(o.Authority) || o.AmountCents < 0 || o.AmountCents > 9999999 || (o.AmountCents > 0 && o.AmountCents < 50) {
		return o, fmt.Errorf("provide a code, description, authority and a zero or valid fixed fine")
	}
	key := o.Authority + ":" + o.Code
	old := e.st.CitationOffenses[key]
	if old != nil && old.Version != o.Version {
		return o, fmt.Errorf("offense changed; reload the catalog")
	}
	if old == nil && o.Version != 0 {
		return o, fmt.Errorf("offense no longer exists")
	}
	o.Version++
	_, err := e.write(a, EvCitationOffense, refs{}, o)
	return o, err
}

func (s *State) applyCitationOffense(ev ledger.Event) error {
	o, err := decode[CitationOffense](ev)
	if err != nil {
		return err
	}
	if s.CitationOffenses == nil {
		s.CitationOffenses = map[string]*CitationOffense{}
	}
	s.CitationOffenses[o.Authority+":"+o.Code] = &o
	return nil
}

func (e *Engine) validateCitationOffenses(c Citation) error {
	fine := false
	seen := map[string]bool{}
	for _, v := range c.Violations {
		if seen[v.Code] {
			return fmt.Errorf("select each offense only once per citation")
		}
		seen[v.Code] = true
		o := e.st.CitationOffenses[c.Authority+":"+v.Code]
		if o == nil || !o.Active {
			return fmt.Errorf("select an active administrator-configured offense for this authority")
		}
		if v.Description != o.Description || v.AmountCents != o.AmountCents {
			return fmt.Errorf("offense or fine changed; reload the catalog and reselect the offense")
		}
		fine = fine || o.AmountCents > 0
	}
	if c.Fine != fine {
		return fmt.Errorf("fine assessment is determined by the administrator's offense catalog")
	}
	return nil
}
