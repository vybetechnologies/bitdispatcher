package api

import (
	"context"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/cad"

	"strings"
)

func (s *Server) voidCitation(ctx context.Context, a cad.Actor, n string, version int, reason string) (cad.Citation, error) {
	if strings.TrimSpace(reason) == "" || len(reason) > 600 {
		return cad.Citation{}, fmt.Errorf("provide a void reason")
	}
	s.citationMu.Lock()
	defer s.citationMu.Unlock()
	c := s.citationCopy(n)
	if c == nil || c.Version != version || c.Status != "issued" {
		return cad.Citation{}, fmt.Errorf("reload the unpaid issued citation before voiding")
	}
	if c.CheckoutID != "" {
		if !s.citationPaymentsReady() {
			return *c, fmt.Errorf("connect Square to cancel the existing payment link")
		}
		cfg := s.citationSquareConfig()
		state, err := s.squareOrder(ctx, cfg, c)
		if err != nil {
			return *c, err
		}
		if state != "CANCELED" {
			link, order, _ := squareIDs(c.CheckoutID)
			var deleted struct {
				Order string `json:"cancelled_order_id"`
			}
			if err := s.squareRequest(ctx, cfg, "DELETE", squareLinks+"/"+link, nil, &deleted); err != nil || deleted.Order != order {
				return *c, fmt.Errorf("Square did not confirm cancellation. Reload before voiding")
			}
		}
		cleared, err := s.Eng.ClearCitationCheckout(a, n, c.Version, c.CheckoutID)
		if err != nil {
			return *c, err
		}
		version = cleared.Version
	}
	return s.Eng.VoidCitation(a, n, version, reason)
}
