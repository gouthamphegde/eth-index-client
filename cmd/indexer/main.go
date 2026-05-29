// Command indexer runs the eth-index-client block indexer.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gouthamphegde/eth-index-client/internal/banner"
)

// version is set at link time via -ldflags "-X main.version=...".
var version = "v0.0.0-dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "indexer:", err)
		os.Exit(1)
	}
}

func run() error {
	banner.Print(os.Stdout, version)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	fmt.Println("  ➜  Starting ETH Indexer...")
	fmt.Println("  ➜  Initializing Ethereum client...")

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			fmt.Println("  ➜  Shutting down.")
			return nil
		case <-ticker.C:
			fmt.Println("  ➜  Polling block...")
		}
	}
}
