package metrics

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// scrapeTimeout must stay below the scrape timeout of Prometheus, 10 seconds by default, or a slow
// database would hide every other metric too.
const scrapeTimeout = 4 * time.Second

var scrapeErrors = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "metrics_read_errors_total",
	Help: "Scrapes that left out metrics because their source could not be read.",
}, []string{"source"})

// Emit reports the value of one gauge. The label values are in the order of the description.
type Emit func(gauge *prometheus.Desc, value float64, labels ...string)

// OnScrape registers gauges that are read from somewhere, such as the database, each time
// Prometheus asks. If read fails, none of its values is published. Call it once for a source.
func OnScrape(source string, read func(ctx context.Context, emit Emit) error, gauges ...*prometheus.Desc) error {
	scrapeErrors.WithLabelValues(source) // So that it starts at 0.
	return prometheus.Register(&scrapeCollector{source: source, read: read, gauges: gauges})
}

type scrapeCollector struct {
	source string
	read   func(ctx context.Context, emit Emit) error
	gauges []*prometheus.Desc
}

func (c *scrapeCollector) Describe(descriptions chan<- *prometheus.Desc) {
	for _, gauge := range c.gauges {
		descriptions <- gauge
	}
}

func (c *scrapeCollector) Collect(metrics chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), scrapeTimeout)
	defer cancel()
	var read []prometheus.Metric
	err := c.read(ctx, func(gauge *prometheus.Desc, value float64, labels ...string) {
		read = append(read, prometheus.MustNewConstMetric(gauge, prometheus.GaugeValue, value, labels...))
	})
	if err != nil {
		scrapeErrors.WithLabelValues(c.source).Inc()
		slog.Warn("Reading metrics failed", "source", c.source, "error", err)
		return
	}
	for _, metric := range read {
		metrics <- metric
	}
}
