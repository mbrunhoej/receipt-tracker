package db

import (
	"context"

	"github.com/jackc/pgx/v5"

	"common/postgres"
)

// Settings maps the key of each setting to its value.
type Settings map[string]string

// SystemSettings returns the settings of the whole installation.
func (s *Store) SystemSettings(ctx context.Context) (Settings, error) {
	return s.settings(postgres.Named(ctx, "system_settings"), "SELECT key, value FROM system_settings")
}

// SaveSystemSettings stores the given settings, replacing earlier values. Others are kept.
func (s *Store) SaveSystemSettings(ctx context.Context, settings Settings) error {
	keys, values := split(settings)
	_, err := s.pool.Exec(postgres.Named(ctx, "save_system_settings"),
		`INSERT INTO system_settings (key, value)
		SELECT * FROM unnest($1::varchar[], $2::varchar[])
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`,
		keys, values)
	return err
}

// UserSettings returns the settings the owner has saved. It is empty if there are none.
func (s *Store) UserSettings(ctx context.Context, ownerID string) (Settings, error) {
	return s.settings(postgres.Named(ctx, "user_settings"),
		"SELECT key, value FROM user_settings WHERE owner_id = $1", ownerID)
}

// SaveUserSettings stores the given settings of the owner, replacing earlier values. Others are
// kept.
func (s *Store) SaveUserSettings(ctx context.Context, ownerID string, settings Settings) error {
	keys, values := split(settings)
	_, err := s.pool.Exec(postgres.Named(ctx, "save_user_settings"),
		`INSERT INTO user_settings (owner_id, key, value)
		SELECT $1, * FROM unnest($2::varchar[], $3::varchar[])
		ON CONFLICT (owner_id, key) DO UPDATE SET value = EXCLUDED.value`,
		ownerID, keys, values)
	return err
}

// CountOwners returns how many users have saved settings.
func (s *Store) CountOwners(ctx context.Context) (int64, error) {
	var count int64
	err := s.pool.QueryRow(postgres.Named(ctx, "count_owners"),
		"SELECT count(DISTINCT owner_id) FROM user_settings").Scan(&count)
	return count, err
}

// settings runs a query that selects keys and values.
func (s *Store) settings(ctx context.Context, query string, arguments ...any) (Settings, error) {
	// Query reports its error through the rows, so ForEachRow returns it.
	rows, _ := s.pool.Query(ctx, query, arguments...)
	settings := Settings{}
	var key, value string
	_, err := pgx.ForEachRow(rows, []any{&key, &value}, func() error {
		settings[key] = value
		return nil
	})
	return settings, err
}

func split(settings Settings) (keys, values []string) {
	for key, value := range settings {
		keys = append(keys, key)
		values = append(values, value)
	}
	return keys, values
}
