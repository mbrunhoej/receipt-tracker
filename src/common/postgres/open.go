package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxConnections = 15
	openTimeout    = 30 * time.Second
)

// Open makes sure the service's database and tables exist, and connects to it. The schema is SQL
// that creates what is missing; it runs at every start, so it must leave existing tables alone.
// Never build it from input.
func Open(ctx context.Context, config Config, schema string) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()

	if err := ensureDatabase(ctx, config); err != nil {
		return nil, err
	}
	pool, err := connect(ctx, config)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(ctx, schema); err != nil {
		pool.Close()
		return nil, fmt.Errorf("creating tables: %w", err)
	}
	return pool, nil
}

// ensureDatabase creates the service's database if it does not exist.
func ensureDatabase(ctx context.Context, config Config) error {
	conn, err := pgx.Connect(ctx, config.connectionString("postgres"))
	if err != nil {
		return fmt.Errorf("connecting to Postgres: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))

	var exists bool
	query := "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)"
	if err := conn.QueryRow(ctx, query, config.Name).Scan(&exists); err != nil {
		return fmt.Errorf("checking for database %s: %w", config.Name, err)
	}
	if exists {
		return nil
	}
	slog.Info("Creating database", "name", config.Name)
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{config.Name}.Sanitize()); err != nil {
		return fmt.Errorf("creating database %s: %w", config.Name, err)
	}
	return nil
}

func connect(ctx context.Context, config Config) (*pgxpool.Pool, error) {
	poolConfig, err := pgxpool.ParseConfig(config.connectionString(config.Name))
	if err != nil {
		return nil, fmt.Errorf("configuring the database connection: %w", err)
	}
	poolConfig.MaxConns = maxConnections
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("connecting to database %s: %w", config.Name, err)
	}
	return pool, nil
}
