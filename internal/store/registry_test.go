package store

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestTokenFromRow(t *testing.T) {
	usdc := "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48"
	tests := []struct {
		name     string
		addr     string
		symbol   string
		decimals int16
		tokType  string
		wantErr  string
		wantAddr common.Address
	}{
		{
			name:     "valid usdc",
			addr:     usdc,
			symbol:   "USDC",
			decimals: 6,
			tokType:  "stablecoin",
			wantAddr: common.HexToAddress(usdc),
		},
		{
			name:     "checksummed address still parses",
			addr:     "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48",
			symbol:   "USDC",
			decimals: 6,
			tokType:  "stablecoin",
			wantAddr: common.HexToAddress(usdc),
		},
		{
			name:     "invalid address",
			addr:     "not-an-address",
			symbol:   "BAD",
			decimals: 6,
			tokType:  "stablecoin",
			wantErr:  "invalid address",
		},
		{
			name:     "zero address",
			addr:     "0x0000000000000000000000000000000000000000",
			symbol:   "ZERO",
			decimals: 18,
			tokType:  "native",
			wantErr:  "invalid address",
		},
		{
			name:     "negative decimals",
			addr:     usdc,
			symbol:   "USDC",
			decimals: -1,
			tokType:  "stablecoin",
			wantErr:  "invalid decimals",
		},
		{
			name:     "decimals overflow",
			addr:     usdc,
			symbol:   "USDC",
			decimals: 256,
			tokType:  "stablecoin",
			wantErr:  "invalid decimals",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tokenFromRow(tc.addr, tc.symbol, tc.decimals, tc.tokType)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("tokenFromRow: %v", err)
			}
			if got.Address != tc.wantAddr || got.Symbol != tc.symbol || got.Decimals != uint8(tc.decimals) || got.Type != tc.tokType {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestRegisteredTokens(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()

	if err := MigrateUp(dsn); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}
	pool, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	t.Run("seeded ethereum mainnet", func(t *testing.T) {
		tokens, err := RegisteredTokens(ctx, pool, 1)
		if err != nil {
			t.Fatalf("RegisteredTokens: %v", err)
		}
		if len(tokens) != 2 {
			t.Fatalf("len = %d, want 2", len(tokens))
		}
		if tokens[0].Symbol != "USDC" || tokens[1].Symbol != "USDT" {
			t.Fatalf("symbols = %s/%s, want USDC/USDT", tokens[0].Symbol, tokens[1].Symbol)
		}
		wantUSDC := common.HexToAddress("0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48")
		wantUSDT := common.HexToAddress("0xdac17f958d2ee523a2206206994597c13d831ec7")
		if tokens[0].Address != wantUSDC || tokens[0].Decimals != 6 || tokens[0].Type != "stablecoin" {
			t.Fatalf("USDC = %+v", tokens[0])
		}
		if tokens[1].Address != wantUSDT || tokens[1].Decimals != 6 || tokens[1].Type != "stablecoin" {
			t.Fatalf("USDT = %+v", tokens[1])
		}
	})

	t.Run("empty for unseeded chain", func(t *testing.T) {
		tokens, err := RegisteredTokens(ctx, pool, 999)
		if err != nil {
			t.Fatalf("RegisteredTokens: %v", err)
		}
		if len(tokens) != 0 {
			t.Fatalf("len = %d, want 0", len(tokens))
		}
	})
}
