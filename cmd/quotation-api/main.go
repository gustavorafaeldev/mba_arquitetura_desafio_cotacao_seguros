package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/cache"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/partner"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/platform"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/quotation"
	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/resilience"
)

func main() {
	cfg, err := platform.LoadConfig(platform.Environment())
	if err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}

	ctx, stopListening := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopListening()

	stopTelemetry, err := platform.StartTelemetry(context.Background(), cfg.Telemetry)
	if err != nil {
		log.Fatalf("telemetry: %v", err)
	}

	metrics, err := resilience.NewMetrics()
	if err != nil {
		log.Fatalf("business metrics: %v", err)
	}

	partnerNames := make([]string, len(cfg.Partners))
	for i, p := range cfg.Partners {
		partnerNames[i] = p.Name
		metrics.SetBreakerState(p.Name, resilience.StateClosed)
	}

	breakers := resilience.NewBreakerSet(partnerNames, resilience.BreakerConfig{
		ConsecutiveFailures:   cfg.Resilience.BreakerConsecutive,
		OpenTimeout:           cfg.Resilience.BreakerOpenTimeout,
		HalfOpenMaxRequests:   cfg.Resilience.BreakerHalfOpenMax,
		OnStateChange:         metrics.RecordBreakerTransition,
	})

	baseClient := partner.NewClient(cfg.Resilience.PartnerTimeout)
	protected := partner.NewProtected(baseClient, breakers, metrics)

	quoteCache, err := cache.NewStore(cfg.Redis.URL, cfg.Redis.TTL)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}
	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := quoteCache.Ping(pingCtx); err != nil {
		log.Fatalf("redis ping: %v", err)
	}
	defer func() { _ = quoteCache.Close() }()

	api := quotation.NewAPI(
		quotation.NewService(cfg.Partners, protected, quoteCache, metrics),
		cfg.Tenants,
	)

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           platform.InstrumentHandler(api.Routes(), cfg.Telemetry.ServiceName),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		<-ctx.Done()
		log.Print("quotation-api: signal received, shutting down")
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			log.Printf("quotation-api: forced shutdown: %v", err)
		}
		if err := stopTelemetry(shutdown); err != nil {
			log.Printf("quotation-api: telemetry shutdown: %v", err)
		}
	}()

	log.Printf("quotation-api listening on %s | partners=%d brokers=%v cache_ttl=%s partner_timeout=%s",
		server.Addr, len(cfg.Partners), cfg.Tenants, cfg.Redis.TTL, cfg.Resilience.PartnerTimeout)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server stopped: %v", err)
	}
}