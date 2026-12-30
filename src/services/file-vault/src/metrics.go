package main

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"common/metrics"
	"file-vault/src/db"
)

var (
	uploads = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "files_uploads_total",
		Help: "Uploads by result: stored, too_large, unreadable, invalid, unsupported_type, over_quota, busy or error.",
	}, []string{"result"}), "stored", "too_large", "unreadable", "invalid", "unsupported_type", "over_quota", "busy", "error")
	uploadsInProgress = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "files_uploads_in_progress",
		Help: "Uploads being handled now, not those waiting for their turn. Each one is held in memory, up to 50 MiB.",
	})
	uploadSize = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "files_upload_size_bytes",
		Help:    "Size of the stored files, by the type found in their content.",
		Buckets: []float64{10 << 10, 100 << 10, 500 << 10, 1 << 20, 2 << 20, 5 << 20, 10 << 20, 25 << 20, 50 << 20},
	}, []string{"type"})
	downloads = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "files_downloads_total",
		Help: "Downloads of files that exist: sent, interrupted (by the client or by the storage) or error.",
	}, []string{"result"}), "sent", "interrupted", "error")
	downloadBytes = promauto.NewCounter(prometheus.CounterOpts{
		Name: "files_download_bytes_total",
		Help: "Bytes of files sent to clients, interrupted downloads included.",
	})
	deletions = promauto.NewCounter(prometheus.CounterOpts{
		Name: "files_deleted_total",
		Help: "Files that were deleted.",
	})
	renames = promauto.NewCounter(prometheus.CounterOpts{
		Name: "files_renamed_total",
		Help: "Files that were renamed.",
	})
	inconsistencies = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "files_inconsistencies_total",
		Help: "Changes that failed between the storage and the database: orphaned_object (content without metadata, which nothing cleans up) or missing_object (metadata without content, until the deletion is repeated).",
	}, []string{"kind"}), "orphaned_object", "missing_object")
	storageDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "object_storage_operation_duration_seconds",
		Help:    "Time the object storage took for an operation. For a download, until its content starts.",
		Buckets: metrics.DurationBuckets,
	}, []string{"operation"})
	storageErrors = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "object_storage_operation_errors_total",
		Help: "Operations on the object storage that failed.",
	}, []string{"operation"}), "upload", "download", "delete")

	storedFiles = prometheus.NewDesc("files_stored",
		"Files in the database, by type. Like the other gauges about the database, every replica reports all of them.",
		[]string{"type"}, nil)
	storedBytes = prometheus.NewDesc("files_stored_bytes",
		"Total size of the files in the database, by type.", []string{"type"}, nil)
	fileOwners = prometheus.NewDesc("files_owners",
		"Users with at least one file.", nil, nil)
	largestOwner = prometheus.NewDesc("files_largest_owner_bytes",
		"Total size of the files of the user who stores the most. There are no quotas.", nil, nil)
)

// measuredStorage measures the operations of another contentStore.
type measuredStorage struct{ contentStore }

func (m measuredStorage) Upload(ctx context.Context, name string, content []byte) error {
	start := time.Now()
	err := m.contentStore.Upload(ctx, name, content)
	measureStorage("upload", start, err)
	return err
}

func (m measuredStorage) Download(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	start := time.Now()
	content, size, err := m.contentStore.Download(ctx, name)
	measureStorage("download", start, err)
	return content, size, err
}

func (m measuredStorage) Delete(ctx context.Context, name string) error {
	start := time.Now()
	err := m.contentStore.Delete(ctx, name)
	measureStorage("delete", start, err)
	return err
}

func measureStorage(operation string, start time.Time, err error) {
	storageDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
	if err != nil {
		storageErrors.WithLabelValues(operation).Inc()
	}
}

// typeLabel limits the labels to known types. Files stored by the Python version have the type that
// the client claimed, which can be anything.
func typeLabel(fileType string) string {
	if fileType == heicType || slices.Contains(storableTypes, fileType) {
		return fileType
	}
	return "other"
}

func registerStoreMetrics(store *db.Store) error {
	return metrics.OnScrape("database", func(ctx context.Context, emit metrics.Emit) error {
		statistics, err := store.Statistics(ctx)
		if err != nil {
			return err
		}
		files, bytes := map[string]int64{"other": 0, heicType: 0}, map[string]int64{}
		for _, known := range storableTypes {
			files[known] = 0
		}
		for _, stored := range statistics.Types {
			label := typeLabel(stored.Type)
			files[label] += stored.Files
			bytes[label] += stored.Bytes
		}
		for label, count := range files {
			emit(storedFiles, float64(count), label)
			emit(storedBytes, float64(bytes[label]), label)
		}
		emit(fileOwners, float64(statistics.Owners))
		emit(largestOwner, float64(statistics.LargestOwnerBytes))
		return nil
	}, storedFiles, storedBytes, fileOwners, largestOwner)
}
