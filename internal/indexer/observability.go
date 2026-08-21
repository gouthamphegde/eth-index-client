package indexer

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

const instrumentationName = "github.com/gouthamphegde/eth-index-client/internal/indexer"

type observability struct {
	tracer              trace.Tracer
	attributes          attribute.Set
	ticks               metric.Int64Counter
	tickDuration        metric.Float64Histogram
	errors              metric.Int64Counter
	chainTip            metric.Int64Gauge
	lastIndexed         metric.Int64Gauge
	lag                 metric.Int64Gauge
	blocks              metric.Int64Counter
	blockDuration       metric.Float64Histogram
	logicalTransactions metric.Int64Counter
	finalizedBlocks     metric.Int64Counter
	reorgs              metric.Int64Counter
	reorgDepth          metric.Int64Histogram
}

func newObservability(chainName string, chainID uint64) (observability, error) {
	meter := otel.Meter(instrumentationName)
	attributes := attribute.NewSet(
		attribute.String("eth.chain.name", chainName),
		attribute.Int64("eth.chain.id", int64(chainID)),
	)

	ticks, err := meter.Int64Counter("eth_indexer.tick.count",
		metric.WithDescription("Number of indexer polling ticks."),
		metric.WithUnit("{tick}"),
	)
	if err != nil {
		return observability{}, err
	}
	tickDuration, err := meter.Float64Histogram("eth_indexer.tick.duration",
		metric.WithDescription("Indexer polling tick duration."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.01, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30, 60),
	)
	if err != nil {
		return observability{}, err
	}
	indexerErrors, err := meter.Int64Counter("eth_indexer.error.count",
		metric.WithDescription("Number of indexer tick failures."),
		metric.WithUnit("{error}"),
	)
	if err != nil {
		return observability{}, err
	}
	chainTip, err := meter.Int64Gauge("eth_indexer.chain.tip",
		metric.WithDescription("Latest block reported by the Ethereum node."),
		metric.WithUnit("{block}"),
	)
	if err != nil {
		return observability{}, err
	}
	lastIndexed, err := meter.Int64Gauge("eth_indexer.block.last_indexed",
		metric.WithDescription("Latest block committed by the indexer."),
		metric.WithUnit("{block}"),
	)
	if err != nil {
		return observability{}, err
	}
	lag, err := meter.Int64Gauge("eth_indexer.block.lag",
		metric.WithDescription("Distance between the chain tip and the last indexed block."),
		metric.WithUnit("{block}"),
	)
	if err != nil {
		return observability{}, err
	}
	blocks, err := meter.Int64Counter("eth_indexer.block.processed.count",
		metric.WithDescription("Number of blocks committed by the indexer."),
		metric.WithUnit("{block}"),
	)
	if err != nil {
		return observability{}, err
	}
	blockDuration, err := meter.Float64Histogram("eth_indexer.block.processing.duration",
		metric.WithDescription("Block enrichment, reconciliation, and persistence duration."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.01, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30),
	)
	if err != nil {
		return observability{}, err
	}
	logicalTransactions, err := meter.Int64Counter("eth_indexer.transaction.processed.count",
		metric.WithDescription("Number of logical value movements committed by the indexer."),
		metric.WithUnit("{transaction}"),
	)
	if err != nil {
		return observability{}, err
	}
	finalizedBlocks, err := meter.Int64Counter("eth_indexer.block.finalized.count",
		metric.WithDescription("Number of blocks promoted to finalized."),
		metric.WithUnit("{block}"),
	)
	if err != nil {
		return observability{}, err
	}
	reorgs, err := meter.Int64Counter("eth_indexer.reorg.count",
		metric.WithDescription("Number of detected chain reorganizations."),
		metric.WithUnit("{reorg}"),
	)
	if err != nil {
		return observability{}, err
	}
	reorgDepth, err := meter.Int64Histogram("eth_indexer.reorg.depth",
		metric.WithDescription("Number of orphaned block heights in a chain reorganization."),
		metric.WithUnit("{block}"),
		metric.WithExplicitBucketBoundaries(1, 2, 3, 5, 8, 13, 21, 34, 55, 64),
	)
	if err != nil {
		return observability{}, err
	}

	return observability{
		tracer:              otel.Tracer(instrumentationName),
		attributes:          attributes,
		ticks:               ticks,
		tickDuration:        tickDuration,
		errors:              indexerErrors,
		chainTip:            chainTip,
		lastIndexed:         lastIndexed,
		lag:                 lag,
		blocks:              blocks,
		blockDuration:       blockDuration,
		logicalTransactions: logicalTransactions,
		finalizedBlocks:     finalizedBlocks,
		reorgs:              reorgs,
		reorgDepth:          reorgDepth,
	}, nil
}

func (o observability) startTick(ctx context.Context) (context.Context, trace.Span, time.Time) {
	ctx, span := o.tracer.Start(ctx, "indexer.tick", trace.WithSpanKind(trace.SpanKindInternal))
	return ctx, span, time.Now()
}

func (o observability) finishTick(ctx context.Context, span trace.Span, started time.Time, err error) {
	status := "success"
	if err != nil {
		status = "error"
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		errorType := "transient"
		switch {
		case errors.Is(err, ErrDeepReorg):
			errorType = "deep_reorg"
		case errors.Is(err, ErrChainGap):
			errorType = "chain_gap"
		}
		o.errors.Add(ctx, 1, metric.WithAttributeSet(o.attributes),
			metric.WithAttributes(attribute.String("error.type", errorType)))
	}
	o.ticks.Add(ctx, 1, metric.WithAttributeSet(o.attributes),
		metric.WithAttributes(attribute.String("status", status)))
	o.tickDuration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributeSet(o.attributes))
	span.End()
}

func (o observability) recordProgress(ctx context.Context, tip, lastIndexed uint64) {
	o.chainTip.Record(ctx, int64(tip), metric.WithAttributeSet(o.attributes))
	o.lastIndexed.Record(ctx, int64(lastIndexed), metric.WithAttributeSet(o.attributes))
	lag := uint64(0)
	if tip > lastIndexed {
		lag = tip - lastIndexed
	}
	o.lag.Record(ctx, int64(lag), metric.WithAttributeSet(o.attributes))
}

func (o observability) startBlock(ctx context.Context, number uint64) (context.Context, trace.Span, time.Time) {
	ctx, span := o.tracer.Start(ctx, "indexer.process_block",
		trace.WithAttributes(attribute.Int64("eth.block.number", int64(number))),
	)
	return ctx, span, time.Now()
}

func (o observability) finishBlock(ctx context.Context, span trace.Span, started time.Time, transactions int, committed bool, err error) {
	o.blockDuration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributeSet(o.attributes))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		span.End()
		return
	}
	if !committed {
		span.SetAttributes(attribute.Bool("eth.block.reorg_detected", true))
		span.End()
		return
	}
	span.SetAttributes(attribute.Int("eth.block.logical_transactions", transactions))
	o.blocks.Add(ctx, 1, metric.WithAttributeSet(o.attributes))
	o.logicalTransactions.Add(ctx, int64(transactions), metric.WithAttributeSet(o.attributes))
	span.End()
}

func (o observability) recordReorg(ctx context.Context, depth uint64) {
	o.reorgs.Add(ctx, 1, metric.WithAttributeSet(o.attributes))
	o.reorgDepth.Record(ctx, int64(depth), metric.WithAttributeSet(o.attributes))
	trace.SpanFromContext(ctx).AddEvent("chain reorganization",
		trace.WithAttributes(attribute.Int64("eth.reorg.depth", int64(depth))),
	)
}

func (o observability) recordFinalized(ctx context.Context, count int) {
	o.finalizedBlocks.Add(ctx, int64(count), metric.WithAttributeSet(o.attributes))
}
