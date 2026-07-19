CREATE TABLE IF NOT EXISTS evm_client.transactions (
    ref_id UUID PRIMARY KEY,
    tx_hash TEXT NOT NULL,
    from_address TEXT NOT NULL,
    to_address TEXT,
    amount NUMERIC(78, 0) NOT NULL,
    fee NUMERIC(78, 0) NOT NULL,
    token TEXT NOT NULL,
    block_hash TEXT NOT NULL,
    block_height BIGINT NOT NULL,
    chain_id BIGINT NOT NULL
);
