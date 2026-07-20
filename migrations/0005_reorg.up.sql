-- Index transactions by (chain_id, block_height) so reorg rewinds
-- (DELETE ... WHERE block_height > $n) and finality scans are efficient.
CREATE INDEX IF NOT EXISTS transactions_chain_block_idx
    ON evm_client.transactions (chain_id, block_height);
