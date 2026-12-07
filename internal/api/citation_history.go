package api

import (
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"sort"
	"time"
)

type citationHistoryEntry struct {
	Number      string                  `json:"number"`
	Status      string                  `json:"status"`
	Fine        bool                    `json:"fine"`
	AmountCents int64                   `json:"amountCents"`
	Issued      time.Time               `json:"issued"`
	Officer     string                  `json:"officer"`
	Location    string                  `json:"location"`
	Violations  []cad.CitationViolation `json:"violations"`
	VoidReason  string                  `json:"voidReason,omitempty"`
}

func citationHistory(st *cad.State, person, agency string) []citationHistoryEntry {
	out := []citationHistoryEntry{}
	for _, c := range st.Citations {
		if c.PersonID == person && (c.Agency == "" || c.Agency == agency) && c.Status != "draft" {
			out = append(out, citationHistoryEntry{Number: c.Number, Status: c.Status, Fine: c.Fine, AmountCents: c.AmountCents, Issued: c.Issued, Officer: c.Officer, Location: c.Location, Violations: c.Violations, VoidReason: c.VoidReason})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Issued.After(out[j].Issued) })
	return out
}
