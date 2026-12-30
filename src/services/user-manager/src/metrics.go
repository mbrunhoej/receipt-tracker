package main

import (
	"context"
	"errors"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"common/metrics"
	"user-manager/src/db"
)

var (
	registrations = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "users_registrations_total",
		Help: "Attempts to register: success, unreadable, missing_field, invalid_username, invalid_password, username_taken, rate_limited, closed (no room for more accounts), busy or error.",
	}, []string{"result"}), "success", "unreadable", "missing_field", "invalid_username", "invalid_password", "username_taken", "rate_limited", "closed", "busy", "error")
	rejectedCredentials = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "users_rejected_credentials_total",
		Help: "Registrations refused by a rule for usernames or passwords, by rule.",
	}, []string{"rule"})
	lookups = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "users_lookups_total",
		Help: "Lookups of an account, which every login makes: found, not_found or error.",
	}, []string{"result"}), "found", "not_found", "error")
	hashDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "users_password_hash_duration_seconds",
		Help:    "Time spent on hashing a new password with bcrypt.",
		Buckets: []float64{.05, .1, .2, .3, .5, .75, 1, 2, 5},
	})
	accounts = prometheus.NewDesc("users_accounts",
		"Accounts in the database. Every replica reports all of them.", nil, nil)
)

func countRegistration(result string) {
	registrations.WithLabelValues(result).Inc()
}

// ruleLabel names the rule of validation.go that refused a username or password.
func ruleLabel(err error) string {
	for rule, broken := range map[string]error{
		"username_characters": errUsernameCharacters,
		"username_start":      errUsernameStart,
		"username_short":      errUsernameShort,
		"username_long":       errUsernameLong,
		"password_encoding":   errPasswordEncoding,
		"password_short":      errPasswordShort,
		"password_long":       errPasswordLong,
		"password_space":      errPasswordSpace,
		"password_bytes":      errPasswordBytes,
	} {
		if errors.Is(err, broken) {
			return rule
		}
	}
	return "other"
}

func registerStoreMetrics(store *db.Store) error {
	return metrics.OnScrape("database", func(ctx context.Context, emit metrics.Emit) error {
		count, err := store.CountUsers(ctx)
		if err != nil {
			return err
		}
		emit(accounts, float64(count))
		return nil
	}, accounts)
}
