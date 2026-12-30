package main

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"common/metrics"
	"config-store/src/db"
)

var (
	settingsReads = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "settings_reads_total",
		Help: "Reads of the settings, by scope (system or user) and result (success or error). Every login reads the system's.",
	}, []string{"scope", "result"})
	settingsSaves = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "settings_saves_total",
		Help: "Attempts of users to save their settings: success, unreadable, invalid or error.",
	}, []string{"result"}), "success", "unreadable", "invalid", "error")
	settingsRejected = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "settings_rejected_fields_total",
		Help: "Settings that were missing or out of range when a user tried to save them.",
	}, []string{"setting", "reason"})
	settingsSource = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "settings_user_values_served_total",
		Help: "Values returned for a user's settings, by source: the user's own or the system default.",
	}, []string{"setting", "source"})
	systemValue = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "settings_system_value",
		Help: "Value of each system setting in config.yaml. The unit is in the setting's name.",
	}, []string{"setting"})
	usersWithSettings = prometheus.NewDesc("settings_users_with_own_settings",
		"Users who have saved settings. Every replica reports all of them.", nil, nil)
)

func countRead(scope string, ok bool) {
	result := "success"
	if !ok {
		result = "error"
	}
	settingsReads.WithLabelValues(scope, result).Inc()
}

func countSources(saved db.Settings) {
	for _, s := range userSettings {
		source := "default"
		if _, own := saved[s.key]; own {
			source = "user"
		}
		settingsSource.WithLabelValues(s.key, source).Inc()
	}
}

// showSystemSettings publishes the settings of the configuration file, which are public.
func showSystemSettings(system db.Settings) {
	for _, s := range systemSettings {
		if value, ok := s.parse(system[s.key]); ok {
			systemValue.WithLabelValues(s.key).Set(float64(value))
		}
	}
}

func registerStoreMetrics(store *db.Store) error {
	return metrics.OnScrape("database", func(ctx context.Context, emit metrics.Emit) error {
		count, err := store.CountOwners(ctx)
		if err != nil {
			return err
		}
		emit(usersWithSettings, float64(count))
		return nil
	}, usersWithSettings)
}
