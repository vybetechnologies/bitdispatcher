package api

import (
	"context"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/url"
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
			return *c, fmt.Errorf("connect Stripe so the existing checkout can be expired first")
		}
		session, err := s.stripeCitationRequest(ctx, "GET", "/"+url.PathEscape(c.CheckoutID), nil, "")
		if err != nil {
			return *c, err
		}
		if session.PaymentStatus == "paid" {
			_ = s.Eng.SettleCitation(n, session.ID, session.PaymentIntent, "reconcile:"+session.ID, session.Amount, session.Currency)
			return *c, fmt.Errorf("this citation has been paid; manage refunds in Stripe")
		}
		if session.Status == "open" {
			session, err = s.stripeCitationRequest(ctx, "POST", "/"+url.PathEscape(c.CheckoutID)+"/expire", nil, fmt.Sprintf("void-%s-%d", n, c.Version))
			if err != nil {
				return *c, err
			}
		}
		if session.Status != "expired" {
			return *c, fmt.Errorf("checkout is being processed; retry later")
		}
		cleared, err := s.Eng.ClearCitationCheckout(a, n, c.Version, c.CheckoutID)
		if err != nil {
			return *c, err
		}
		version = cleared.Version
	}
	return s.Eng.VoidCitation(a, n, version, reason)
}
