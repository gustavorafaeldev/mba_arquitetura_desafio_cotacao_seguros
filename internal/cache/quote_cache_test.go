package cache_test

import (
	"context"
	"testing"
	"time"

	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/cache"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/partner"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/quotation"
	"github.com/alicebob/miniredis/v2"
)

func TestPartnerKeyIncludesTenant(t *testing.T) {
	req := quotation.Request{
		Driver:  quotation.Driver{Document: "12345678901", BirthYear: 1985},
		Vehicle: quotation.Vehicle{Plate: "abc1d23", Year: 2020, ValueCents: 100},
		Coverage: "comprehensive",
	}
	_ = req.Normalize()

	keyA := quotation.PartnerCacheKey("corretora-a", "partner-flaky", req)
	keyB := quotation.PartnerCacheKey("corretora-b", "partner-flaky", req)
	if keyA == keyB {
		t.Fatalf("keys must differ by tenant: %s", keyA)
	}
	if want := "prumo:quote:v1:corretora-a:partner-flaky:ABC1D23:12345678901:1985:comprehensive:2020:100"; keyA != want {
		t.Fatalf("key %q, want %q", keyA, want)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()

	store, err := cache.NewStore("redis://"+mr.Addr(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	req := quotation.Request{
		Driver:  quotation.Driver{Document: "1", BirthYear: 1990},
		Vehicle: quotation.Vehicle{Plate: "XYZ9Z99", Year: 2019, ValueCents: 500},
	}
	_ = req.Normalize()
	key := quotation.PartnerCacheKey("corretora-a", "partner-slow", req)
	quote := partner.Quote{Partner: "partner-slow", PremiumCents: 999, Currency: "BRL"}

	ctx := context.Background()
	if err := store.Set(ctx, key, quote); err != nil {
		t.Fatal(err)
	}
	entry, err := store.Get(ctx, key)
	if err != nil || entry == nil || entry.Quote.PremiumCents != 999 {
		t.Fatalf("cache round-trip failed: %#v err=%v", entry, err)
	}
}