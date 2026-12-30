package main

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"common/metrics"
	"receipt-manager/src/db"
)

var (
	receiptsSaved = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "receipts_saved_total",
		Help: "Receipts stored, by operation: create or update.",
	}, []string{"operation"}), "create", "update")
	receiptFields = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "receipts_saved_fields_total",
		Help: "Optional fields that were filled in when a receipt was saved.",
	}, []string{"operation", "field"})
	receiptsRejected = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "receipts_rejected_total",
		Help: "Receipts that were not saved because of what the user sent: unreadable, missing_name, invalid_value, not_found or too_many.",
	}, []string{"reason"}), "unreadable", "missing_name", "invalid_value", "not_found", "too_many")
	listSize = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "receipts_list_size",
		Help:    "Receipts returned for one request. The web UI asks for all of a user's receipts at once.",
		Buckets: []float64{0, 1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000},
	})
	fileOperations = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "receipts_file_operations_total",
		Help: "Files that were attached to a receipt, renamed, removed and deleted, or only detached because another receipt has them.",
	}, []string{"operation"}), "attach", "rename", "delete", "detach")
	fileInconsistencies = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "receipts_file_inconsistencies_total",
		Help: "Files that file-vault renamed or deleted while the receipt could not be changed. Repeating the request repairs it.",
	}, []string{"operation"}), "rename", "delete")

	receiptsStored = prometheus.NewDesc("receipts_stored",
		"Receipts in the database. Like the other gauges about the database, every replica reports all of them.", nil, nil)
	receiptOwners = prometheus.NewDesc("receipts_owners",
		"Users with at least one receipt.", nil, nil)
	receiptsWithFiles = prometheus.NewDesc("receipts_with_files",
		"Receipts that have at least one file.", nil, nil)
	attachedFiles = prometheus.NewDesc("receipts_attached_files",
		"Links between a receipt and a file.", nil, nil)
	receiptDeadlines = prometheus.NewDesc("receipts_by_deadline",
		"Receipts by deadline (right_of_complaint or warranty) and its state: none, active, ending_soon (within 30 days) or expired. The day changes at midnight UTC.",
		[]string{"deadline", "state"}, nil)
)

func countSaved(operation string, receipt db.NewReceipt) {
	receiptsSaved.WithLabelValues(operation).Inc()
	for field, filled := range map[string]bool{
		"shop":               receipt.Shop != nil,
		"purchase_date":      receipt.PurchaseDate != nil,
		"right_of_complaint": receipt.RightOfComplaintExpiration != nil,
		"warranty":           receipt.WarrantyExpiration != nil,
	} {
		if filled {
			receiptFields.WithLabelValues(operation, field).Inc()
		}
	}
}

func registerStoreMetrics(store *db.Store) error {
	return metrics.OnScrape("database", func(ctx context.Context, emit metrics.Emit) error {
		statistics, err := store.Statistics(ctx)
		if err != nil {
			return err
		}
		emit(receiptsStored, float64(statistics.Receipts))
		emit(receiptOwners, float64(statistics.Owners))
		emit(receiptsWithFiles, float64(statistics.WithFiles))
		emit(attachedFiles, float64(statistics.AttachedFiles))
		for deadline, count := range map[string]db.DeadlineCount{
			"right_of_complaint": statistics.RightOfComplaint,
			"warranty":           statistics.Warranty,
		} {
			emit(receiptDeadlines, float64(count.None), deadline, "none")
			emit(receiptDeadlines, float64(count.Active), deadline, "active")
			emit(receiptDeadlines, float64(count.EndingSoon), deadline, "ending_soon")
			emit(receiptDeadlines, float64(count.Expired), deadline, "expired")
		}
		return nil
	}, receiptsStored, receiptOwners, receiptsWithFiles, attachedFiles, receiptDeadlines)
}
