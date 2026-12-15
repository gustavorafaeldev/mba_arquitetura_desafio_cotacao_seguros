package partner

import (
	"context"
	"errors"
	"time"

	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/platform"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/resilience"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

const protectedTracer = "partner/protected"

// Protected wraps a Client with per-partner circuit breakers and latency metrics.
type Protected struct {
	inner    *Client
	breakers *resilience.BreakerSet
	metrics  *resilience.Metrics
}

// NewProtected creates a resilient partner client.
func NewProtected(inner *Client, breakers *resilience.BreakerSet, metrics *resilience.Metrics) *Protected {
	return &Protected{inner: inner, breakers: breakers, metrics: metrics}
}

// Quote calls the partner when the breaker allows; open circuits short-circuit without HTTP.
func (p *Protected) Quote(ctx context.Context, partner platform.Partner, request any) (Quote, error) {
	tracer := otel.Tracer(protectedTracer)
	ctx, span := tracer.Start(ctx, "partner.Quote")
	span.SetAttributes(attribute.String("partner", partner.Name))
	defer span.End()

	start := time.Now()
	result, err := p.breakers.Execute(partner.Name, func() (any, error) {
		return p.inner.Quote(ctx, partner, request)
	})
	if p.metrics != nil {
		p.metrics.RecordPartnerLatency(partner.Name, time.Since(start).Seconds())
	}

	if err != nil {
		if errors.Is(err, resilience.ErrCircuitOpen) {
			span.SetAttributes(attribute.Bool("partner.circuit_breaker.short_circuit", true))
			span.SetStatus(codes.Ok, "short-circuited")
			return Quote{}, &CircuitOpenError{Partner: partner.Name}
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		var failure *Error
		if errors.As(err, &failure) {
			return Quote{}, err
		}
		return Quote{}, err
	}

	quote := result.(Quote)
	span.SetStatus(codes.Ok, "ok")
	return quote, nil
}

// CircuitOpenError indicates the partner was not invoked.
type CircuitOpenError struct {
	Partner string
}

func (e *CircuitOpenError) Error() string {
	return "circuit breaker open for partner " + e.Partner
}