// Package postgres connects a service to its own Postgres database.
package postgres

import (
	"net"
	"net/url"
	"strconv"

	"common/environment"
)

// Config says how to reach a service's database.
type Config struct {
	Name     string
	Address  string
	Port     int
	Username string
	Password string
}

// LoadConfig reads the DATABASE_* environment variables. The defaults are for local development.
func LoadConfig(defaultName string) (Config, error) {
	port, err := environment.Port("DATABASE_PORT", 5432)
	if err != nil {
		return Config{}, err
	}
	return Config{
		Name:     environment.String("DATABASE_NAME", defaultName),
		Address:  environment.String("DATABASE_ADDRESS", "host.docker.internal"),
		Port:     port,
		Username: environment.String("DATABASE_USERNAME", "postgres"),
		Password: environment.String("DATABASE_PASSWORD", "postgres"),
	}, nil
}

func (c Config) connectionString(database string) string {
	address := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.Username, c.Password),
		Host:   net.JoinHostPort(c.Address, strconv.Itoa(c.Port)),
		Path:   "/" + database,
	}
	return address.String()
}
