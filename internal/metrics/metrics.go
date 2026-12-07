// Package metrics owns the indexer's Prometheus instrumentation.
//
// A single [Metrics] value holds every collector on its own registry (no
// global state), so tests can build independent instances. All recording
// methods are safe on a nil *Metrics, which turns instrumentation off without
// nil checks at call sites.
//
// Metric names share the eth_index_ prefix. Heights are exported as gauges so
// dashboards can derive lag (chain head minus indexed height) with one
// subtraction instead of the indexer computing it.
package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const namespace = "eth_index"

// durationBuckets spans a fast local call (~1ms) to a slow catch-up tick (~30s).
var durationBuckets = []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30}

// Metrics is the indexer's set of Prometheus collectors.
type Metrics struct {
	registry *prometheus.Registry

	chainHead       prometheus.Gauge
	indexedHeight   prometheus.Gauge
	finalizedHeight prometheus.Gauge
	lastTickUnix    prometheus.Gauge
	ticks           *prometheus.CounterVec
	tickDuration    prometheus.Histogram
	blocks          prometheus.Counter
	blockTxs        prometheus.Histogram
	valueMovements  *prometheus.CounterVec
	processDuration prometheus.Histogram
	persistDuration prometheus.Histogram
	blocksFinalized prometheus.Counter
	reorgs          prometheus.Counter
	reorgDepth      prometheus.Histogram
	rpcRequests     *prometheus.CounterVec
	rpcDuration     *prometheus.HistogramVec
}

// New builds the collectors and registers them, along with the Go runtime and
// process collectors, on a fresh registry. version, chain and chainID are
// exported once as labels on eth_index_build_info.
func New(version, chain string, chainID uint64) *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		chainHead: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace, Name: "chain_head_block",
			Help: "Latest block number reported by the RPC node.",
		}),
		indexedHeight: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace, Name: "indexed_block",
			Help: "Highest block number committed to the database.",
		}),
		finalizedHeight: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace, Name: "finalized_block",
			Help: "Height at or below which stored blocks are marked finalized.",
		}),
		lastTickUnix: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace, Name: "last_successful_tick_timestamp_seconds",
			Help: "Unix time of the last poll that completed without error.",
		}),
		ticks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Name: "ticks_total",
			Help: "Polling ticks, by result (ok or error).",
		}, []string{"result"}),
		tickDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: namespace, Name: "tick_duration_seconds",
			Help: "Wall time of one polling tick (fetch, persist, finalize).", Buckets: durationBuckets,
		}),
		blocks: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: namespace, Name: "blocks_processed_total",
			Help: "Blocks committed to the database (reprocessed blocks after a reorg count again).",
		}),
		blockTxs: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: namespace, Name: "block_value_movements",
			Help:    "Logical value-movement rows produced per block.",
			Buckets: []float64{0, 10, 50, 100, 200, 300, 500, 750, 1000, 2000},
		}),
		valueMovements: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Name: "value_movements_total",
			Help: "Logical value-movement rows written, by asset (native or token).",
		}, []string{"asset"}),
		processDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: namespace, Name: "block_fetch_duration_seconds",
			Help: "Time to fetch and decode one block from RPC.", Buckets: durationBuckets,
		}),
		persistDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: namespace, Name: "block_persist_duration_seconds",
			Help: "Time to write one block and its rows to Postgres.", Buckets: durationBuckets,
		}),
		blocksFinalized: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: namespace, Name: "blocks_finalized_total",
			Help: "Blocks promoted from unfinalized to finalized.",
		}),
		reorgs: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: namespace, Name: "reorgs_total",
			Help: "Chain reorganizations detected and rewound.",
		}),
		reorgDepth: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: namespace, Name: "reorg_depth_blocks",
			Help:    "Blocks orphaned per reorg (old max height minus fork height).",
			Buckets: []float64{1, 2, 3, 4, 6, 8, 12, 16, 32, 64},
		}),
		rpcRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Name: "rpc_requests_total",
			Help: "Ethereum JSON-RPC calls, by method and result (ok or error).",
		}, []string{"method", "result"}),
		rpcDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace, Name: "rpc_request_duration_seconds",
			Help: "Ethereum JSON-RPC call latency, by method.", Buckets: durationBuckets,
		}, []string{"method"}),
	}

	buildInfo := prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: namespace, Name: "build_info",
		Help: "Always 1; labels carry the binary version and indexed chain.",
		ConstLabels: prometheus.Labels{
			"version": version, "chain": chain, "chain_id": strconv.FormatUint(chainID, 10),
		},
	})
	buildInfo.Set(1)

	// Pre-create the label pairs dashboards query, so rates read 0 rather
	// than "no data" before the first error or token transfer.
	for _, r := range []string{"ok", "error"} {
		m.ticks.WithLabelValues(r)
	}
	for _, a := range []string{"native", "token"} {
		m.valueMovements.WithLabelValues(a)
	}

	m.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		buildInfo,
		m.chainHead, m.indexedHeight, m.finalizedHeight, m.lastTickUnix,
		m.ticks, m.tickDuration,
		m.blocks, m.blockTxs, m.valueMovements,
		m.processDuration, m.persistDuration,
		m.blocksFinalized, m.reorgs, m.reorgDepth,
		m.rpcRequests, m.rpcDuration,
	)
	return m
}

// Handler serves the registry in the Prometheus exposition format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{Registry: m.registry})
}

// Registry exposes the underlying registry (for tests and extra collectors).
func (m *Metrics) Registry() *prometheus.Registry { return m.registry }

// SetChainHead records the latest block number the node reported.
func (m *Metrics) SetChainHead(n uint64) {
	if m == nil {
		return
	}
	m.chainHead.Set(float64(n))
}

// ObserveTick records one polling tick's duration and outcome.
func (m *Metrics) ObserveTick(d time.Duration, err error) {
	if m == nil {
		return
	}
	m.tickDuration.Observe(d.Seconds())
	if err != nil {
		m.ticks.WithLabelValues("error").Inc()
		return
	}
	m.ticks.WithLabelValues("ok").Inc()
	m.lastTickUnix.Set(float64(time.Now().Unix()))
}

// ObserveBlockFetch records the time to fetch and decode one block.
func (m *Metrics) ObserveBlockFetch(d time.Duration) {
	if m == nil {
		return
	}
	m.processDuration.Observe(d.Seconds())
}

// ObserveBlockCommitted records a block written to the database: its height,
// the time the write took, and how many native and token rows it carried.
func (m *Metrics) ObserveBlockCommitted(number uint64, persist time.Duration, native, token int) {
	if m == nil {
		return
	}
	m.persistDuration.Observe(persist.Seconds())
	m.indexedHeight.Set(float64(number))
	m.blocks.Inc()
	m.blockTxs.Observe(float64(native + token))
	m.valueMovements.WithLabelValues("native").Add(float64(native))
	m.valueMovements.WithLabelValues("token").Add(float64(token))
}

// ObserveReorg records a reorg that orphaned depth blocks.
func (m *Metrics) ObserveReorg(depth uint64) {
	if m == nil {
		return
	}
	m.reorgs.Inc()
	m.reorgDepth.Observe(float64(depth))
}

// SetIndexedBlock records the highest stored height outside a block commit:
// at startup (resumed or fresh) and after a reorg rewinds to the ancestor.
func (m *Metrics) SetIndexedBlock(n uint64) {
	if m == nil {
		return
	}
	m.indexedHeight.Set(float64(n))
}

// ObserveFinalized records the finality line and how many blocks crossed it.
func (m *Metrics) ObserveFinalized(height uint64, promoted int) {
	if m == nil {
		return
	}
	m.finalizedHeight.Set(float64(height))
	m.blocksFinalized.Add(float64(promoted))
}

// ObserveRPC records one JSON-RPC call. Its signature matches the observer
// hook the ethrpc client accepts.
func (m *Metrics) ObserveRPC(method string, d time.Duration, err error) {
	if m == nil {
		return
	}
	result := "ok"
	if err != nil {
		result = "error"
	}
	m.rpcRequests.WithLabelValues(method, result).Inc()
	m.rpcDuration.WithLabelValues(method).Observe(d.Seconds())
}
