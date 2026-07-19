CREATE SCHEMA IF NOT EXISTS evm_client;

SET SEARCH_PATH = evm_client;

CREATE TABLE IF NOT EXISTS evm_client.blocks (
    chain_id BIGINT NOT NULL,
    block_number BIGINT NOT NULL,
    block_hash TEXT NOT NULL,
    parent_hash TEXT NOT NULL,
    block_time TIMESTAMP NOT NULL,
    block_state TEXT NOT NULL,
    block_processing_status TEXT NOT NULL
);