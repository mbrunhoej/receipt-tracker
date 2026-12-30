// Package db stores user accounts in Postgres.
package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"common/postgres"
)

// Config says how to reach the service's database.
type Config = postgres.Config

// Store reads and writes user accounts.
type Store struct {
	pool *pgxpool.Pool
}

// Open makes sure the database and its tables exist, then connects to it.
func Open(ctx context.Context, config Config) (*Store, error) {
	pool, err := postgres.Open(ctx, config, createUsersTable)
	if err != nil {
		return nil, err
	}
	return &Store{pool: pool}, nil
}

// Close closes every connection.
func (s *Store) Close() {
	s.pool.Close()
}
