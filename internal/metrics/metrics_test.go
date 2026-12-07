package metrics

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestNilMetricsIsNoop(t *testing.T) {
	var m *Metrics
	// None of these may panic on a nil receiver.
	m.SetChainHead(1)
	m.SetIndexedBlock(1)
	m.ObserveTick(time.Second, nil)
	m.ObserveBlockFetch(time.Second)
	m.ObserveBlockCommitted(1, time.Second, 1, 1)
	m.ObserveReorg(1)
	m.ObserveFinalized(1, 1)
	m.ObserveRPC("eth_blockNumber", time.Second, nil)
}

func TestRecordsIndexerProgress(t *testing.T) {
	m := New("v1.2.3", "ethereum", 1)

	m.SetChainHead(110)
	m.ObserveBlockCommitted(100, 5*time.Millisecond, 3, 2)
	m.ObserveBlockCommitted(101, 5*time.Millisecond, 4, 0)
	m.ObserveFinalized(46, 2)
	m.ObserveReorg(3)
	m.SetIndexedBlock(98)
	m.ObserveTick(time.Second, nil)
	m.ObserveTick(time.Second, errors.New("boom"))

	checks := []struct {
		name string
		got  float64
		want float64
	}{
		{"chain head", testutil.ToFloat64(m.chainHead), 110},
		{"indexed height after reorg", testutil.ToFloat64(m.indexedHeight), 98},
		{"finalized height", testutil.ToFloat64(m.finalizedHeight), 46},
		{"blocks", testutil.ToFloat64(m.blocks), 2},
		{"native rows", testutil.ToFloat64(m.valueMovements.WithLabelValues("native")), 7},
		{"token rows", testutil.ToFloat64(m.valueMovements.WithLabelValues("token")), 2},
		{"finalized blocks", testutil.ToFloat64(m.blocksFinalized), 2},
		{"reorgs", testutil.ToFloat64(m.reorgs), 1},
		{"ok ticks", testutil.ToFloat64(m.ticks.WithLabelValues("ok")), 1},
		{"error ticks", testutil.ToFloat64(m.ticks.WithLabelValues("error")), 1},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if testutil.ToFloat64(m.lastTickUnix) == 0 {
		t.Error("last successful tick timestamp not set")
	}
}

func TestObserveRPCLabelsResult(t *testing.T) {
	m := New("dev", "ethereum", 1)
	m.ObserveRPC("eth_blockNumber", time.Millisecond, nil)
	m.ObserveRPC("eth_blockNumber", time.Millisecond, errors.New("timeout"))
	m.ObserveRPC("eth_getBlockByNumber", time.Millisecond, nil)

	if got := testutil.ToFloat64(m.rpcRequests.WithLabelValues("eth_blockNumber", "ok")); got != 1 {
		t.Errorf("eth_blockNumber ok = %v, want 1", got)
	}
	if got := testutil.ToFloat64(m.rpcRequests.WithLabelValues("eth_blockNumber", "error")); got != 1 {
		t.Errorf("eth_blockNumber error = %v, want 1", got)
	}
	if got := testutil.CollectAndCount(m.rpcDuration); got != 2 {
		t.Errorf("rpc duration series = %d, want 2 (one per method)", got)
	}
}

func TestHandlerExposesMetrics(t *testing.T) {
	m := New("v1.2.3", "ethereum", 1)
	m.SetChainHead(42)

	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body, _ := io.ReadAll(rec.Body)
	for _, want := range []string{
		`eth_index_build_info{chain="ethereum",chain_id="1",version="v1.2.3"} 1`,
		"eth_index_chain_head_block 42",
		`eth_index_ticks_total{result="error"} 0`,
		"go_goroutines",
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("exposition missing %q", want)
		}
	}
}

func TestPoolCollectorEmitsEverySeries(t *testing.T) {
	// pgxpool.New connects lazily, so an unreachable DSN still yields a pool
	// whose Stat is readable without a database.
	pool, err := pgxpool.New(context.Background(), "postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()
	c := newPoolCollector(pool)
	if got, want := testutil.CollectAndCount(c), 10; got != want {
		t.Errorf("pool series = %d, want %d", got, want)
	}
	if problems, err := testutil.CollectAndLint(c); err != nil || len(problems) > 0 {
		t.Errorf("lint: err=%v problems=%v", err, problems)
	}
}
