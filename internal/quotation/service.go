package quotation

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/cache"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/partner"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/platform"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/resilience"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const serviceTracer = "quotation/service"

// ErrNoQuotesAvailable is returned when no partner quote could be obtained live or from cache.
var ErrNoQuotesAvailable = errors.New("no partner quotes available")

// QuoteCache abstracts Redis for tests.
type QuoteCache interface {
	Get(ctx context.Context, key string) (*cache.Entry, error)
	Set(ctx context.Context, key string, quote partner.Quote) error
}

type Quoter interface {
	Quote(ctx context.Context, p platform.Partner, request any) (partner.Quote, error)
}

type Service struct {
	partners []platform.Partner
	quoter   Quoter
	cache    QuoteCache
	metrics  *resilience.Metrics
}

func NewService(partners []platform.Partner, quoter Quoter, quoteCache QuoteCache, metrics *resilience.Metrics) *Service {
	return &Service{partners: partners, quoter: quoter, cache: quoteCache, metrics: metrics}
}

func (s *Service) Quote(ctx context.Context, tenant string, request Request) (Response, error) {
	start := time.Now()
	tracer := otel.Tracer(serviceTracer)
	ctx, span := tracer.Start(ctx, "quotation.aggregate")
	span.SetAttributes(attribute.String("tenant_id", tenant))
	defer span.End()

	forPartner := partnerRequest{Broker: tenant, Request: request}

	quotes := make([]partner.Quote, 0, len(s.partners))
	provenance := make([]QuoteProvenance, 0, len(s.partners))
	missing := 0

	for _, p := range s.partners {
		key := PartnerCacheKey(tenant, p.Name, request)

		if s.cache != nil {
			if entry, err := s.cache.Get(ctx, key); err == nil && entry != nil {
				ageMs := time.Since(entry.CachedAt).Milliseconds()
				quotes = append(quotes, entry.Quote)
				provenance = append(provenance, QuoteProvenance{
					Partner:    p.Name,
					Source:     "cache",
					CacheAgeMs: &ageMs,
				})
				if s.metrics != nil {
					s.metrics.RecordCacheLookup("hit")
				}
				span.SetAttributes(attribute.Bool("quotation.cache.hit", true))
				span.AddEvent("cache.hit", trace.WithAttributes(attribute.String("partner", p.Name)))
				continue
			}
			if s.metrics != nil {
				s.metrics.RecordCacheLookup("miss")
			}
		}

		quote, err := s.quoter.Quote(ctx, p, forPartner)
		if err == nil {
			quotes = append(quotes, quote)
			provenance = append(provenance, QuoteProvenance{Partner: p.Name, Source: "live"})
			if s.cache != nil {
				_ = s.cache.Set(ctx, key, quote)
			}
			continue
		}

		// Fallback: stale cache when live path failed (partner error or breaker open).
		if s.cache != nil {
			if entry, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && entry != nil {
				ageMs := time.Since(entry.CachedAt).Milliseconds()
				quotes = append(quotes, entry.Quote)
				provenance = append(provenance, QuoteProvenance{
					Partner:    p.Name,
					Source:     "cache",
					CacheAgeMs: &ageMs,
				})
				if s.metrics != nil {
					s.metrics.RecordCacheLookup("hit")
				}
				continue
			}
		}

		missing++
		provenance = append(provenance, QuoteProvenance{Partner: p.Name, Source: "unavailable"})
		_ = err
	}

	if len(quotes) == 0 {
		span.SetStatus(codes.Error, "no quotes")
		return Response{}, ErrNoQuotesAvailable
	}

	sort.Slice(quotes, func(i, j int) bool {
		return quotes[i].PremiumCents < quotes[j].PremiumCents
	})

	degraded := missing > 0
	for _, item := range provenance {
		if item.Source != "live" {
			degraded = true
			break
		}
	}

	resp := Response{
		TenantID:     tenant,
		Quotes:       quotes,
		ElapsedMs:    time.Since(start).Milliseconds(),
		Degraded:     degraded,
		Provenance:   provenance,
		MissingCount: missing,
	}
	span.SetStatus(codes.Ok, "ok")
	return resp, nil
}