// Command indexer runs the eth-index-client block indexer and its
// administrative subcommands.
//
// Usage:
//
//	indexer                  # run the indexer
//	indexer migrate up       # apply all pending migrations
//	indexer migrate down     # roll back exactly one migration
//	indexer migrate version  # print current schema version
//	indexer version          # print binary version
//	indexer chains           # list registered chains and chain IDs
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"golang.org/x/sync/errgroup"

	"github.com/gouthamphegde/eth-index-client/internal/config"
	"github.com/gouthamphegde/eth-index-client/internal/ethrpc"
	"github.com/gouthamphegde/eth-index-client/internal/handler"
	"github.com/gouthamphegde/eth-index-client/internal/health"
	blockindexer "github.com/gouthamphegde/eth-index-client/internal/indexer"
	"github.com/gouthamphegde/eth-index-client/internal/metrics"
	"github.com/gouthamphegde/eth-index-client/internal/processor"
	"github.com/gouthamphegde/eth-index-client/internal/store"
)

// version is set at link time via -ldflags "-X main.version=...".
var version = "v0.0.0-dev"

func main() {
	args := os.Args[1:]
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := config.LoadStartupEnv(); err != nil {
		logger.Error("load startup environment", "error", err)
		os.Exit(1)
	}

	cfg, err := config.Load("")
	if err != nil {
		logger.Error("load config", "error", err)
		os.Exit(1)
	}

	switch {
	case len(args) == 0:
		err = run(logger, cfg)
	case args[0] == "migrate":
		err = runMigrate(args[1:], cfg)
	case args[0] == "version":
		err = runVersion()
	case args[0] == "chains":
		err = runChains(cfg)
	default:
		err = fmt.Errorf("unknown command %q", args[0])
	}

	if err != nil {
		logger.Error("indexer stopped", "error", err)
		os.Exit(1)
	}
}

func runChains(cfg config.Config) error {
	for _, name := range cfg.ChainNames() {
		chain, err := cfg.Chain(name)
		if err != nil {
			return fmt.Errorf("lookup chain %s: %w", name, err)
		}
		fmt.Printf("%s %d\n", name, chain.ChainID)
	}
	return nil
}

func run(logger *slog.Logger, cfg config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.InfoContext(ctx, "starting indexer", "version", version)

	chain, err := cfg.Chain(cfg.ActiveChain)
	if err != nil {
		return fmt.Errorf("load chain: %w", err)
	}
	if err := chain.RequireRPCURL(); err != nil {
		return err
	}
	logger.InfoContext(ctx, "loaded config",
		"chain", chain.Name,
		"chain_id", chain.ChainID,
		"finality_depth", chain.FinalityDepth,
		"confirmations", chain.Confirmations,
		"block_time", chain.BlockTime,
		"max_lag", chain.MaxLag,
		"max_blocks_per_tick", chain.MaxBlocksPerTick,
		"tracing", chain.TraceEnabled,
	)

	m := metrics.New(version, chain.Name, chain.ChainID)

	client, err := ethrpc.New(ctx, chain, ethrpc.WithObserver(m.ObserveRPC))
	if err != nil {
		return fmt.Errorf("dial %s: %w", chain.Name, err)
	}
	defer client.Close()
	logger.InfoContext(ctx, "connected to Ethereum RPC", "chain", chain.Name)

	if err := cfg.RequireDatabaseURL(); err != nil {
		return err
	}
	pool, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer pool.Close()
	m.RegisterPool(pool)
	logger.InfoContext(ctx, "Postgres pool ready")

	// Reorg deletes/finality scans use migration 0005's transactions index;
	// InsertBlock's upsert requires migration 0004's unique key.
	const minSchemaVersion uint = 5
	schemaVersion, dirty, err := store.MigrateVersion(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("check schema version: %w", err)
	}
	if dirty {
		return fmt.Errorf("schema is dirty at version %d; repair before starting (indexer migrate)", schemaVersion)
	}
	if schemaVersion < minSchemaVersion {
		return fmt.Errorf("schema version %d is below required %d; run: indexer migrate up", schemaVersion, minSchemaVersion)
	}

	tokens, err := store.RegisteredTokens(ctx, pool, client.ChainID())
	if err != nil {
		return fmt.Errorf("load token registry: %w", err)
	}
	tokenAddrs := make([]common.Address, len(tokens))
	for i, tok := range tokens {
		tokenAddrs[i] = tok.Address
	}
	if len(tokens) == 0 {
		logger.WarnContext(ctx, "token registry empty; only native ETH value movements will be flattened")
	} else {
		logger.InfoContext(ctx, "loaded token registry", "tokens", len(tokens))
	}

	blockProcessor := processor.New(client, client.ChainID(), tokenAddrs)
	runner, err := blockindexer.New(
		client,
		blockProcessor,
		handler.NewPostgres(pool, logger),
		store.NewBlockProgress(pool, client.ChainID()),
		store.NewChainState(pool, client.ChainID()),
		blockindexer.Options{
			Interval:         chain.BlockTime,
			FinalityDepth:    chain.FinalityDepth,
			Confirmations:    chain.Confirmations,
			MaxBlocksPerTick: chain.MaxBlocksPerTick,
			MaxLag:           chain.MaxLag,
			StartBlock:       chain.StartBlock,
			Logger:           logger,
			Recorder:         m,
		},
	)
	if err != nil {
		return err
	}

	readiness := map[string]health.Check{
		"postgres": func(ctx context.Context) error {
			c, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			return pool.Ping(c)
		},
		"rpc": func(ctx context.Context) error {
			c, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			_, err := client.LatestBlockNumber(c)
			return err
		},
		"indexer_initialized": func(context.Context) error {
			if !runner.Ready() {
				return errors.New("indexer not initialized")
			}
			return nil
		},
		"indexer_fresh": func(context.Context) error {
			last := runner.LastTick()
			if last.IsZero() {
				return errors.New("no successful tick yet")
			}
			if d := time.Since(last); d > 3*chain.BlockTime {
				return fmt.Errorf("no successful tick in %s", d)
			}
			return nil
		},
	}

	g, gctx := errgroup.WithContext(ctx)
	httpServer := health.New(cfg.HTTPAddr, logger, readiness)
	httpServer.Handle("GET /metrics", m.Handler())
	g.Go(func() error {
		return httpServer.Run(gctx)
	})
	g.Go(func() error {
		return runner.Run(gctx)
	})
	if err := g.Wait(); err != nil {
		return err
	}
	logger.Info("shutting down")
	return nil
}

func runMigrate(args []string, cfg config.Config) error {
	if len(args) == 0 {
		return fmt.Errorf("migrate: subcommand required (one of: up, down, version)")
	}

	if err := cfg.RequireDatabaseURL(); err != nil {
		return err
	}
	dsn := cfg.DatabaseURL

	switch args[0] {
	case "up":
		if err := store.MigrateUp(dsn); err != nil {
			return err
		}
		fmt.Println("migrate: up: ok")
		return nil
	case "down":
		if err := store.MigrateDown(dsn); err != nil {
			return err
		}
		fmt.Println("migrate: down: ok")
		return nil
	case "version":
		v, dirty, err := store.MigrateVersion(dsn)
		if err != nil {
			return err
		}
		if v == 0 && !dirty {
			fmt.Println("migrate: version: none applied")
			return nil
		}
		fmt.Printf("migrate: version=%d dirty=%t\n", v, dirty)
		return nil
	default:
		return fmt.Errorf("migrate: unknown subcommand %q (want: up, down, version)", args[0])
	}
}

func runVersion() error {
	fmt.Println(version)
	return nil
}
