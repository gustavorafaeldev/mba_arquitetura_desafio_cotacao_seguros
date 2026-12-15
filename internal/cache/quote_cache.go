package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/GuilhermeOliveira591/mba_arquitetura_desafio_cotacao_seguros/internal/partner"
	"github.com/redis/go-redis/v9"
)

// Entry wraps a cached partner quote with metadata for audit and client disclosure.
type Entry struct {
	Quote      partner.Quote `json:"quote"`
	CachedAt   time.Time     `json:"cached_at"`
	Source     string        `json:"source"`
}

// Store reads and writes partner-level quote cache entries in Redis.
type Store struct {
	client *redis.Client
	ttl    time.Duration
}

// NewStore connects to Redis; url format redis://host:port/db.
func NewStore(url string, ttl time.Duration) (*Store, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("redis url: %w", err)
	}
	return &Store{client: redis.NewClient(opt), ttl: ttl}, nil
}

// Ping verifies connectivity during boot.
func (s *Store) Ping(ctx context.Context) error {
	return s.client.Ping(ctx).Err()
}

// Close releases the Redis client.
func (s *Store) Close() error {
	return s.client.Close()
}

// Get returns a cache entry or nil if missing.
func (s *Store) Get(ctx context.Context, key string) (*Entry, error) {
	raw, err := s.client.Get(ctx, key).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entry Entry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}

// Set stores a quote with TTL.
func (s *Store) Set(ctx context.Context, key string, quote partner.Quote) error {
	entry := Entry{
		Quote:    quote,
		CachedAt: time.Now().UTC(),
		Source:   "partner",
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return s.client.Set(ctx, key, raw, s.ttl).Err()
}

// Invalidate removes one key (explicit invalidation path).
func (s *Store) Invalidate(ctx context.Context, key string) error {
	return s.client.Del(ctx, key).Err()
}

// KeysMatching is for tests only.
func KeysMatching(key string) bool {
	return strings.HasPrefix(key, "prumo:quote:v1:")
}