package resilience_test

import (
	"errors"
	"testing"
	"time"

	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/resilience"
)

func TestBreakerOpensAfterFiveConsecutiveFailuresWithoutCallingPartner(t *testing.T) {
	var calls int
	set := resilience.NewBreakerSet([]string{"partner-flaky"}, resilience.BreakerConfig{
		ConsecutiveFailures: 5,
		OpenTimeout:         time.Minute,
		HalfOpenMaxRequests: 2,
	})

	fail := func() (any, error) {
		calls++
		return nil, errors.New("partner 503")
	}

	for i := 0; i < 5; i++ {
		if _, err := set.Execute("partner-flaky", fail); err == nil {
			t.Fatalf("attempt %d expected error", i+1)
		}
	}
	if calls != 5 {
		t.Fatalf("before open: %d calls, want 5", calls)
	}

	if _, err := set.Execute("partner-flaky", fail); !errors.Is(err, resilience.ErrCircuitOpen) {
		t.Fatalf("expected open circuit, got %v", err)
	}
	if calls != 5 {
		t.Fatalf("with circuit open: %d calls, want still 5 (no partner call)", calls)
	}
	if set.StateOf("partner-flaky") != resilience.StateOpen {
		t.Fatalf("state %s, want open", set.StateOf("partner-flaky"))
	}
}