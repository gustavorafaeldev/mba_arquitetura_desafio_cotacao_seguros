package resilience

import (
	"context"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const scope = "github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/resilience"

// Metrics holds business instruments documented in README.md.
type Metrics struct {
	breakerState        metric.Int64ObservableGauge
	breakerTransitions  metric.Int64Counter
	cacheLookups        metric.Int64Counter
	partnerLatency      metric.Float64Histogram
	stateByPartner      map[string]int64
	mu                  sync.RWMutex
}

// NewMetrics registers OTel business metrics on the global meter provider.
func NewMetrics() (*Metrics, error) {
	meter := otel.Meter(scope)

	breakerState, err := meter.Int64ObservableGauge(
		"quotation_circuit_breaker_state",
		metric.WithDescription("Current circuit breaker state per partner (0=closed, 1=open, 2=half_open)"),
	)
	if err != nil {
		return nil, err
	}

	breakerTransitions, err := meter.Int64Counter(
		"quotation_circuit_breaker_transitions_total",
		metric.WithDescription("Circuit breaker state transitions per partner"),
	)
	if err != nil {
		return nil, err
	}

	cacheLookups, err := meter.Int64Counter(
		"quotation_cache_lookups_total",
		metric.WithDescription("Cache lookups labeled by result hit or miss"),
	)
	if err != nil {
		return nil, err
	}

	partnerLatency, err := meter.Float64Histogram(
		"quotation_partner_request_duration_seconds",
		metric.WithDescription("Latency of partner quote calls at the application boundary"),
		metric.WithUnit("s"),
	)
	if err != nil {
		return nil, err
	}

	m := &Metrics{
		breakerState:       breakerState,
		breakerTransitions: breakerTransitions,
		cacheLookups:       cacheLookups,
		partnerLatency:     partnerLatency,
		stateByPartner:     make(map[string]int64),
	}

	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		m.mu.RLock()
		defer m.mu.RUnlock()
		for partner, value := range m.stateByPartner {
			o.ObserveInt64(breakerState, value, metric.WithAttributes(attribute.String("partner", partner)))
		}
		return nil
	}, breakerState)
	if err != nil {
		return nil, err
	}

	return m, nil
}

func stateCode(s State) int64 {
	switch s {
	case StateClosed:
		return 0
	case StateOpen:
		return 1
	case StateHalfOpen:
		return 2
	default:
		return 0
	}
}

// RecordBreakerTransition updates gauge and counter when a breaker changes state.
func (m *Metrics) RecordBreakerTransition(partner string, from, to State) {
	m.mu.Lock()
	m.stateByPartner[partner] = stateCode(to)
	m.mu.Unlock()

	m.breakerTransitions.Add(context.Background(), 1,
		metric.WithAttributes(
			attribute.String("partner", partner),
			attribute.String("from_state", from.String()),
			attribute.String("to_state", to.String()),
		))
}

// SetBreakerState sets the observable gauge value (for startup / tests).
func (m *Metrics) SetBreakerState(partner string, s State) {
	m.mu.Lock()
	m.stateByPartner[partner] = stateCode(s)
	m.mu.Unlock()
}

// RecordCacheLookup increments hit or miss.
func (m *Metrics) RecordCacheLookup(result string) {
	m.cacheLookups.Add(context.Background(), 1, metric.WithAttributes(attribute.String("result", result)))
}

// RecordPartnerLatency records seconds at the resilient client boundary.
func (m *Metrics) RecordPartnerLatency(partner string, seconds float64) {
	m.partnerLatency.Record(context.Background(), seconds, metric.WithAttributes(attribute.String("partner", partner)))
}