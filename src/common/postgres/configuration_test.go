package postgres

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// Moved here from the services, where it was TC41, TC32 and TC24.
func TestConnectionStringRoundTrip(t *testing.T) {
	t.Parallel()
	for _, password := range []string{"postgres", "p@ss:/?#%", "p@ss:/?#% word", "a b&c=d+é", `quote'"\`} {
		t.Run(password, func(t *testing.T) {
			t.Parallel()
			config := Config{
				Name: "receipt_manager", Address: "db.example", Port: 6543,
				Username: "svc@team", Password: password,
			}
			parsed, err := pgx.ParseConfig(config.connectionString("other"))
			if err != nil {
				t.Fatal(err)
			}
			if parsed.Password != password {
				t.Errorf("password = %q, want %q", parsed.Password, password)
			}
			if parsed.User != config.Username || parsed.Host != config.Address ||
				parsed.Port != 6543 || parsed.Database != "other" {
				t.Errorf("parsed %q at %q:%d/%q", parsed.User, parsed.Host, parsed.Port, parsed.Database)
			}
		})
	}
}
