package main

import (
	"context"
	"errors"
	"net"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// valkeyStore remembers which tokens are live, and whose they are.
type valkeyStore struct {
	client *redis.Client
}

// newValkeyStore does not connect yet, so the service can start before Valkey does.
func newValkeyStore(address string, port int) *valkeyStore {
	return &valkeyStore{client: redis.NewClient(&redis.Options{
		Addr:                  net.JoinHostPort(address, strconv.Itoa(port)),
		ContextTimeoutEnabled: true,
	})}
}

func (s *valkeyStore) SaveToken(ctx context.Context, token, userID string, expire time.Duration) error {
	return s.client.Set(ctx, tokenKey(token), userID, expire).Err()
}

func (s *valkeyStore) FindToken(ctx context.Context, token string) (string, error) {
	userID, err := s.client.Get(ctx, tokenKey(token)).Result()
	if errors.Is(err, redis.Nil) {
		return "", errTokenNotFound
	}
	return userID, err
}

func (s *valkeyStore) Close() error {
	return s.client.Close()
}

// tokenKey is the key the Python version used, so its tokens stay valid.
func tokenKey(token string) string {
	return token + ":id"
}
