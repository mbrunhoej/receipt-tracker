package main

import (
	"common/environment"
	"common/postgres"
)

type configuration struct {
	rootPath string
	version  string
	port     int
	database postgres.Config
}

func loadConfiguration() (configuration, error) {
	port, err := environment.Port("PORT", 8004)
	if err != nil {
		return configuration{}, err
	}
	database, err := postgres.LoadConfig("user_manager")
	if err != nil {
		return configuration{}, err
	}
	return configuration{
		rootPath: environment.String("ROOT_PATH", "/api/user-manager"),
		version:  environment.String("VERSION", "0.0.0"),
		port:     port,
		database: database,
	}, nil
}
