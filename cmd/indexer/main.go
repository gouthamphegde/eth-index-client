// Command indexer runs the eth-index-client block indexer and its
// administrative subcommands.
//
// Usage:
//
//	indexer                  # run the indexer
//	indexer migrate up       # apply all pending migrations
//	indexer migrate down     # roll back exactly one migration
//	indexer migrate version  # print current schema version
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/gouthamphegde/eth-index-client/internal/banner"
	"github.com/gouthamphegde/eth-index-client/internal/config"
	"github.com/gouthamphegde/eth-index-client/internal/cursor"
	"github.com/gouthamphegde/eth-index-client/internal/ethrpc"
	"github.com/gouthamphegde/eth-index-client/internal/handler"
	blockindexer "github.com/gouthamphegde/eth-index-client/internal/indexer"
	"github.com/gouthamphegde/eth-index-client/internal/processor"
	"github.com/gouthamphegde/eth-index-client/internal/store"
)

// version is set at link time via -ldflags "-X main.version=...".
var version = "v0.0.0-dev"

// chainName is the chain the indexer follows. Will become a flag/config when
// we support more than one.
const chainName = "ethereum"

func main() {
	args := os.Args[1:]

	if err := config.LoadStartupEnv(); err != nil {
		fmt.Fprintln(os.Stderr, "indexer:", err)
		os.Exit(1)
	}

	var err error
	switch {
	case len(args) == 0:
		err = run()
	case args[0] == "migrate":
		err = runMigrate(args[1:])
	default:
		err = fmt.Errorf("unknown command %q", args[0])
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "indexer:", err)
		os.Exit(1)
	}
}

func run() error {
	banner.Print(os.Stdout, version)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(chainName)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	fmt.Printf("  ➜  Loaded config: chain=%s chain_id=%d finality_depth=%d block_time=%s tracing=%t\n",
		cfg.Name, cfg.ChainID, cfg.FinalityDepth, cfg.BlockTime, cfg.TraceEnabled)

	client, err := ethrpc.New(ctx, cfg)
	if err != nil {
		return fmt.Errorf("dial %s: %w", cfg.Name, err)
	}
	defer client.Close()
	fmt.Println("  ➜  Connected.")

	dsn, err := config.DatabaseURL()
	if err != nil {
		return err
	}
	pool, err := store.Open(ctx, dsn)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer pool.Close()
	fmt.Println("  ➜  Postgres pool ready.")

	blockProcessor, err := processor.New(client, processor.ProcessorOptions{TraceEnabled: cfg.TraceEnabled})
	if err != nil {
		return err
	}
	runner, err := blockindexer.New(
		client,
		blockProcessor,
		handler.NewLogger(os.Stdout),
		cursor.NewFile(cfg.CursorPath),
		blockindexer.Options{
			Interval:         cfg.BlockTime,
			FinalityDepth:    cfg.FinalityDepth,
			MaxBlocksPerTick: 25,
			StartBlock:       cfg.StartBlock,
			ErrorWriter:      os.Stderr,
		},
	)
	if err != nil {
		return err
	}
	if err := runner.Run(ctx); err != nil {
		return err
	}
	fmt.Println("  ➜  Shutting down.")
	return nil
}

func runMigrate(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("migrate: subcommand required (one of: up, down, version)")
	}

	dsn, err := config.DatabaseURL()
	if err != nil {
		return err
	}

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
