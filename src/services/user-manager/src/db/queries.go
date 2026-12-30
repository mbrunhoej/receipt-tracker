package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"common/postgres"
)

var (
	ErrUserExists   = errors.New("user already exists")
	ErrUserNotFound = errors.New("user not found")
)

// Postgres error codes, see https://www.postgresql.org/docs/current/errcodes-appendix.html
const (
	uniqueViolation          = "23505"
	characterNotInRepertoire = "22021"
)

// User is a stored account.
type User struct {
	ID           int32
	Username     string
	PasswordHash string
}

// CountUsers returns the number of accounts.
func (s *Store) CountUsers(ctx context.Context) (int64, error) {
	var count int64
	err := s.pool.QueryRow(postgres.Named(ctx, "count_users"), "SELECT count(*) FROM users").Scan(&count)
	return count, err
}

// InsertUser stores a new account. It returns ErrUserExists if the username is taken.
func (s *Store) InsertUser(ctx context.Context, username, passwordHash string) error {
	_, err := s.pool.Exec(postgres.Named(ctx, "insert_user"),
		`INSERT INTO users (username, password_hash, created_at, updated_at)
		VALUES ($1, $2, now(), now())`,
		username, passwordHash)
	if hasCode(err, uniqueViolation) {
		return ErrUserExists
	}
	return err
}

// GetUser finds an account by its exact username. It returns ErrUserNotFound if there is none.
func (s *Store) GetUser(ctx context.Context, username string) (User, error) {
	var user User
	err := s.pool.QueryRow(postgres.Named(ctx, "get_user"),
		"SELECT id, username, password_hash FROM users WHERE username = $1", username).
		Scan(&user.ID, &user.Username, &user.PasswordHash)
	// Postgres rejects text it cannot store, such as a NUL byte, so no user can have that name.
	if errors.Is(err, pgx.ErrNoRows) || hasCode(err, characterNotInRepertoire) {
		return User{}, ErrUserNotFound
	}
	return user, err
}

func hasCode(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}
