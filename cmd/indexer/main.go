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
	"time"

	"github.com/gouthamphegde/eth-index-client/internal/banner"
	"github.com/gouthamphegde/eth-index-client/internal/config"
	"github.com/gouthamphegde/eth-index-client/internal/ethrpc"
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
	fmt.Printf("  ➜  Loaded config: chain=%s chain_id=%d finality_depth=%d block_time=%s\n",
		cfg.Name, cfg.ChainID, cfg.FinalityDepth, cfg.BlockTime)

	fmt.Printf("  ➜  Dialing %s...\n", cfg.RPCURL)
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

	return poll(ctx, client, cfg.BlockTime)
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

// poll prints the head block on a fixed interval. On the first tick it also
// fetches the full block at the current tip to exercise BlockByNumber.
func poll(ctx context.Context, client *ethrpc.Client, interval time.Duration) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	firstTick := true
	for {
		select {
		case <-ctx.Done():
			fmt.Println("  ➜  Shutting down.")
			return nil
		case <-ticker.C:
			n, err := client.LatestBlockNumber(ctx)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  ✗  latest block: %v\n", err)
				continue
			}
			fmt.Printf("  ➜  Tip block=%d\n", n)

			if firstTick {
				b, err := client.BlockByNumber(ctx, n)
				if err != nil {
					fmt.Fprintf(os.Stderr, "  ✗  fetch block %d: %v\n", n, err)
					continue
				}
				fmt.Printf("  ➜  Block %d: hash=%s txs=%d\n", b.NumberU64(), b.Hash().Hex(), len(b.Transactions()))
				firstTick = false
			}
		}
	}
}
