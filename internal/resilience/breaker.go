package resilience

import (
	"errors"
	"sync"
	"time"

	"github.com/sony/gobreaker"
)

// State names the three circuit breaker states for metrics and operations.
type State int

const (
	StateClosed State = iota
	StateOpen
	StateHalfOpen
)

func (s State) String() string {
	switch s {
	case StateClosed:
		return "closed"
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half_open"
	default:
		return "unknown"
	}
}

func fromGobreaker(s gobreaker.State) State {
	switch s {
	case gobreaker.StateClosed:
		return StateClosed
	case gobreaker.StateOpen:
		return StateOpen
	case gobreaker.StateHalfOpen:
		return StateHalfOpen
	default:
		return StateClosed
	}
}

// ErrCircuitOpen means the partner was not called because the breaker is open.
var ErrCircuitOpen = errors.New("circuit breaker open")

// BreakerConfig holds parameters defended in docs/sad.md.
type BreakerConfig struct {
	ConsecutiveFailures uint32
	OpenTimeout         time.Duration
	HalfOpenMaxRequests uint32
	OnStateChange       func(partner string, from, to State)
}

// BreakerSet is one circuit breaker per partner (independent insurers).
type BreakerSet struct {
	mu       sync.RWMutex
	breakers map[string]*gobreaker.CircuitBreaker
	onChange func(partner string, from, to State)
}

// NewBreakerSet wires a breaker per partner name.
func NewBreakerSet(partnerNames []string, cfg BreakerConfig) *BreakerSet {
	set := &BreakerSet{
		breakers: make(map[string]*gobreaker.CircuitBreaker, len(partnerNames)),
		onChange: cfg.OnStateChange,
	}
	threshold := cfg.ConsecutiveFailures
	if threshold == 0 {
		threshold = 5
	}
	openFor := cfg.OpenTimeout
	if openFor == 0 {
		openFor = 10 * time.Second
	}
	maxHalf := cfg.HalfOpenMaxRequests
	if maxHalf == 0 {
		maxHalf = 2
	}

	for _, name := range partnerNames {
		partnerName := name
		settings := gobreaker.Settings{
			Name:        partnerName,
			MaxRequests: maxHalf,
			Interval:    0,
			Timeout:     openFor,
			ReadyToTrip: func(counts gobreaker.Counts) bool {
				return counts.ConsecutiveFailures >= threshold
			},
			OnStateChange: func(_ string, from, to gobreaker.State) {
				if set.onChange != nil {
					set.onChange(partnerName, fromGobreaker(from), fromGobreaker(to))
				}
			},
		}
		set.breakers[partnerName] = gobreaker.NewCircuitBreaker(settings)
	}
	return set
}

// Execute runs fn when the circuit allows; open circuits return ErrCircuitOpen without calling fn.
func (s *BreakerSet) Execute(partner string, fn func() (any, error)) (any, error) {
	s.mu.RLock()
	br, ok := s.breakers[partner]
	s.mu.RUnlock()
	if !ok {
		return fn()
	}

	result, err := br.Execute(func() (any, error) {
		return fn()
	})
	if err == nil {
		return result, nil
	}
	if errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests) {
		return nil, ErrCircuitOpen
	}
	return nil, err
}

// StateOf returns the current breaker state for observability.
func (s *BreakerSet) StateOf(partner string) State {
	s.mu.RLock()
	br, ok := s.breakers[partner]
	s.mu.RUnlock()
	if !ok {
		return StateClosed
	}
	return fromGobreaker(br.State())
}