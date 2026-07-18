CREATE SCHEMA IF NOT EXISTS evm_client;

SET SEARCH_PATH = evm_client;

CREATE TABLE IF NOT EXISTS evm_client.blocks (
    id BIGSERIAL PRIMARY KEY,
    chain_id BIGINT NOT NULL,
    block_number BIGINT NOT NULL,
    block_hash VARCHAR(255) NOT NULL,
    parent_hash VARCHAR(255) NOT NULL,
    block_time TIMESTAMP NOT NULL,
    block_state VARCHAR(255) NOT NULL,
    block_processing_status VARCHAR(255) NOT NULL
);