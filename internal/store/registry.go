package store

import (
	"context"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Token is a registered token joined to its contract address.
type Token struct {
	Address  common.Address
	Symbol   string
	Decimals uint8
	Type     string
}

// RegisteredTokens returns registered tokens for chainID from the contracts/tokens registry.
func RegisteredTokens(ctx context.Context, pool *pgxpool.Pool, chainID uint64) ([]Token, error) {
	const q = `
SELECT c.address, t.symbol, t.decimals, t.type
FROM evm_client.tokens t
JOIN evm_client.contracts c ON c.id = t.contract_id
WHERE c.chain_id = $1
ORDER BY t.symbol`

	rows, err := pool.Query(ctx, q, chainID)
	if err != nil {
		return nil, fmt.Errorf("store: registered tokens: %w", err)
	}
	defer rows.Close()

	var tokens []Token
	for rows.Next() {
		var (
			addrHex  string
			symbol   string
			decimals int16
			tokType  string
		)
		if err := rows.Scan(&addrHex, &symbol, &decimals, &tokType); err != nil {
			return nil, fmt.Errorf("store: registered tokens scan: %w", err)
		}
		tok, err := tokenFromRow(addrHex, symbol, decimals, tokType)
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, tok)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: registered tokens rows: %w", err)
	}
	return tokens, nil
}

func tokenFromRow(addrHex, symbol string, decimals int16, tokType string) (Token, error) {
	addr := common.HexToAddress(addrHex)
	if addr == (common.Address{}) {
		return Token{}, fmt.Errorf("store: registered tokens: invalid address %q", addrHex)
	}
	if decimals < 0 || decimals > 255 {
		return Token{}, fmt.Errorf("store: registered tokens: invalid decimals %d for %s", decimals, symbol)
	}
	return Token{
		Address:  addr,
		Symbol:   symbol,
		Decimals: uint8(decimals),
		Type:     tokType,
	}, nil
}
