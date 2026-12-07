package metrics

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// poolStatter is the part of *pgxpool.Pool the collector reads.
type poolStatter interface {
	Stat() *pgxpool.Stat
}

// poolCollector reads pgxpool statistics at scrape time, so values are never
// stale and no background goroutine is needed.
type poolCollector struct {
	pool poolStatter

	acquired, idle, total, max                   *prometheus.Desc
	acquireCount, acquireWait, emptyAcquire      *prometheus.Desc
	canceledAcquire, newConns, destroyedLifetime *prometheus.Desc
}

// RegisterPool exports the connection pool's statistics as
// eth_index_db_pool_* metrics.
func (m *Metrics) RegisterPool(pool *pgxpool.Pool) {
	m.registry.MustRegister(newPoolCollector(pool))
}

func newPoolCollector(pool poolStatter) *poolCollector {
	d := func(name, help string) *prometheus.Desc {
		return prometheus.NewDesc(prometheus.BuildFQName(namespace, "db_pool", name), help, nil, nil)
	}
	return &poolCollector{
		pool:              pool,
		acquired:          d("acquired_connections", "Connections currently checked out of the pool."),
		idle:              d("idle_connections", "Idle connections in the pool."),
		total:             d("total_connections", "All connections the pool holds (acquired, idle and constructing)."),
		max:               d("max_connections", "Configured maximum pool size."),
		acquireCount:      d("acquires_total", "Successful connection acquisitions."),
		acquireWait:       d("acquire_wait_seconds_total", "Total time spent waiting to acquire a connection."),
		emptyAcquire:      d("empty_acquires_total", "Acquisitions that had to wait because the pool was empty."),
		canceledAcquire:   d("canceled_acquires_total", "Acquisitions canceled by their context."),
		newConns:          d("new_connections_total", "Connections opened."),
		destroyedLifetime: d("max_lifetime_destroyed_total", "Connections closed for exceeding their maximum lifetime."),
	}
}

func (c *poolCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{
		c.acquired, c.idle, c.total, c.max,
		c.acquireCount, c.acquireWait, c.emptyAcquire,
		c.canceledAcquire, c.newConns, c.destroyedLifetime,
	} {
		ch <- d
	}
}

func (c *poolCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.pool.Stat()
	gauge := func(d *prometheus.Desc, v float64) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v)
	}
	counter := func(d *prometheus.Desc, v float64) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.CounterValue, v)
	}
	gauge(c.acquired, float64(s.AcquiredConns()))
	gauge(c.idle, float64(s.IdleConns()))
	gauge(c.total, float64(s.TotalConns()))
	gauge(c.max, float64(s.MaxConns()))
	counter(c.acquireCount, float64(s.AcquireCount()))
	counter(c.acquireWait, s.AcquireDuration().Seconds())
	counter(c.emptyAcquire, float64(s.EmptyAcquireCount()))
	counter(c.canceledAcquire, float64(s.CanceledAcquireCount()))
	counter(c.newConns, float64(s.NewConnsCount()))
	counter(c.destroyedLifetime, float64(s.MaxLifetimeDestroyCount()))
}
