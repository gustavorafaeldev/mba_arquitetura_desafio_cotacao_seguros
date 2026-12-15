package quotation

import (
	"context"
	"testing"
	"time"

	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/cache"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/partner"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/platform"
	"github.com/alicebob/miniredis/v2"
)

type seqQuoter struct {
	failNext bool
	quote    partner.Quote
}

func (s *seqQuoter) Quote(_ context.Context, p platform.Partner, _ any) (partner.Quote, error) {
	if s.failNext {
		s.failNext = false
		return partner.Quote{}, &partner.Error{Partner: p.Name, Status: 503}
	}
	q := s.quote
	q.Partner = p.Name
	return q, nil
}

func TestFallbackServesCachedQuoteWhenPartnerFails(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	store, err := cache.NewStore("redis://"+mr.Addr(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	req := validRequest()
	key := PartnerCacheKey("corretora-a", "partner-flaky", req)
	stored := partner.Quote{Partner: "partner-flaky", PremiumCents: 555, Currency: "BRL"}
	if err := store.Set(context.Background(), key, stored); err != nil {
		t.Fatal(err)
	}

	quoter := &seqQuoter{failNext: true, quote: partner.Quote{PremiumCents: 1, Currency: "BRL"}}
	svc := NewService([]platform.Partner{{Name: "partner-flaky", BaseURL: "http://flaky"}}, quoter, store, nil)

	resp, err := svc.Quote(context.Background(), "corretora-a", req)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Quotes) != 1 || resp.Quotes[0].PremiumCents != 555 {
		t.Fatalf("expected cached premium 555, got %+v", resp.Quotes)
	}
	if !resp.Degraded {
		t.Fatal("expected degraded=true when serving cache after live failure")
	}
}