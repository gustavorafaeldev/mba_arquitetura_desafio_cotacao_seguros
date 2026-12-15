package platform

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port      string
	Partners  []Partner
	Tenants   []string
	Telemetry Telemetry
	Redis     RedisConfig
	Resilience ResilienceConfig
}

type RedisConfig struct {
	URL string
	TTL time.Duration
}

type ResilienceConfig struct {
	PartnerTimeout        time.Duration
	BreakerConsecutive    uint32
	BreakerOpenTimeout    time.Duration
	BreakerHalfOpenMax    uint32
}

type Partner struct {
	Name    string
	BaseURL string
}

type Telemetry struct {
	ServiceName string
	Endpoint    string
	Enabled     bool
}

const defaultEndpoints = "partner-slow=http://localhost:9001," +
	"partner-flaky=http://localhost:9002," +
	"partner-degrading=http://localhost:9003"

const defaultTenants = "corretora-a,corretora-b"

const defaultCollector = "http://localhost:4317"

const defaultServiceName = "quotation-api"

const defaultRedisURL = "redis://localhost:6379/0"

func LoadConfig(env func(string) string) (Config, error) {
	cfg := Config{Port: text(env, "PORT", "8080")}

	var err error
	if cfg.Partners, err = parsePartners(text(env, "PARTNER_ENDPOINTS", defaultEndpoints)); err != nil {
		return Config{}, err
	}
	if cfg.Tenants, err = parseTenants(text(env, "TENANTS", defaultTenants)); err != nil {
		return Config{}, err
	}
	if cfg.Telemetry, err = parseTelemetry(env); err != nil {
		return Config{}, err
	}
	if cfg.Redis, err = parseRedis(env); err != nil {
		return Config{}, err
	}
	if cfg.Resilience, err = parseResilience(env); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func parseRedis(env func(string) string) (RedisConfig, error) {
	rawTTL := text(env, "CACHE_TTL_SECONDS", "3600")
	seconds, err := strconv.Atoi(rawTTL)
	if err != nil || seconds <= 0 {
		return RedisConfig{}, fmt.Errorf("CACHE_TTL_SECONDS: %q must be a positive integer", rawTTL)
	}
	if seconds > 86400 {
		return RedisConfig{}, fmt.Errorf("CACHE_TTL_SECONDS: %d exceeds commercial ceiling of 86400s (24h)", seconds)
	}
	return RedisConfig{
	URL: text(env, "REDIS_URL", defaultRedisURL),
		TTL: time.Duration(seconds) * time.Second,
	}, nil
}

func parseResilience(env func(string) string) (ResilienceConfig, error) {
	timeoutMS, err := strconv.Atoi(text(env, "PARTNER_HTTP_TIMEOUT_MS", "2500"))
	if err != nil || timeoutMS <= 0 {
		return ResilienceConfig{}, fmt.Errorf("PARTNER_HTTP_TIMEOUT_MS: must be a positive integer")
	}
	consecutive, err := strconv.Atoi(text(env, "BREAKER_CONSECUTIVE_FAILURES", "5"))
	if err != nil || consecutive <= 0 {
		return ResilienceConfig{}, fmt.Errorf("BREAKER_CONSECUTIVE_FAILURES: must be a positive integer")
	}
	openSec, err := strconv.Atoi(text(env, "BREAKER_OPEN_TIMEOUT_SECONDS", "10"))
	if err != nil || openSec <= 0 {
		return ResilienceConfig{}, fmt.Errorf("BREAKER_OPEN_TIMEOUT_SECONDS: must be a positive integer")
	}
	halfOpen, err := strconv.Atoi(text(env, "BREAKER_HALF_OPEN_MAX_REQUESTS", "2"))
	if err != nil || halfOpen <= 0 {
		return ResilienceConfig{}, fmt.Errorf("BREAKER_HALF_OPEN_MAX_REQUESTS: must be a positive integer")
	}
	return ResilienceConfig{
		PartnerTimeout:     time.Duration(timeoutMS) * time.Millisecond,
		BreakerConsecutive: uint32(consecutive),
		BreakerOpenTimeout: time.Duration(openSec) * time.Second,
		BreakerHalfOpenMax: uint32(halfOpen),
	}, nil
}

func parseTelemetry(env func(string) string) (Telemetry, error) {
	telemetry := Telemetry{
		ServiceName: text(env, "OTEL_SERVICE_NAME", defaultServiceName),
		Endpoint:    strings.TrimSpace(text(env, "OTEL_EXPORTER_OTLP_ENDPOINT", defaultCollector)),
	}

	switch disabled := strings.ToLower(strings.TrimSpace(env("OTEL_SDK_DISABLED"))); disabled {
	case "", "false":
		telemetry.Enabled = true
	case "true":
		return Telemetry{Enabled: false}, nil
	default:
		return Telemetry{}, fmt.Errorf("OTEL_SDK_DISABLED: %q is neither true nor false", disabled)
	}

	if u, err := url.Parse(telemetry.Endpoint); err != nil || u.Scheme == "" || u.Host == "" {
		return Telemetry{}, fmt.Errorf("OTEL_EXPORTER_OTLP_ENDPOINT: %q is not an absolute URL", telemetry.Endpoint)
	}
	return telemetry, nil
}

func parsePartners(raw string) ([]Partner, error) {
	var partners []Partner
	seen := map[string]bool{}

	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}

		name, endpoint, found := strings.Cut(item, "=")
		name, endpoint = strings.TrimSpace(name), strings.TrimSpace(endpoint)
		if !found || name == "" || endpoint == "" {
			return nil, fmt.Errorf("PARTNER_ENDPOINTS: %q is not in the name=url format", item)
		}

		if u, err := url.Parse(endpoint); err != nil || u.Scheme == "" || u.Host == "" {
			return nil, fmt.Errorf("PARTNER_ENDPOINTS: %q is not an absolute URL", endpoint)
		}
		if seen[name] {
			return nil, fmt.Errorf("PARTNER_ENDPOINTS: partner %q is repeated", name)
		}

		seen[name] = true
		partners = append(partners, Partner{Name: name, BaseURL: strings.TrimRight(endpoint, "/")})
	}

	if len(partners) == 0 {
		return nil, fmt.Errorf("PARTNER_ENDPOINTS: at least one partner is required")
	}
	return partners, nil
}

func parseTenants(raw string) ([]string, error) {
	var tenants []string
	for _, t := range strings.Split(raw, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tenants = append(tenants, t)
		}
	}
	if len(tenants) == 0 {
		return nil, fmt.Errorf("TENANTS: at least one broker is required")
	}
	return tenants, nil
}

func Environment() func(string) string { return os.Getenv }

func text(env func(string) string, key, fallback string) string {
	if v := env(key); v != "" {
		return v
	}
	return fallback
}