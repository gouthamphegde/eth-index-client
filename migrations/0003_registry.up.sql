CREATE TABLE IF NOT EXISTS evm_client.contracts (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    chain_id BIGINT NOT NULL,
    name TEXT NOT NULL,
    address TEXT NOT NULL CHECK (address ~ '^0x[0-9a-f]{40}$'),
    contract_type TEXT NOT NULL,
    implementation_address TEXT CHECK (
        implementation_address IS NULL OR implementation_address ~ '^0x[0-9a-f]{40}$'
    ),
    UNIQUE (chain_id, address)
);

CREATE TABLE IF NOT EXISTS evm_client.tokens (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    symbol TEXT NOT NULL,
    decimals SMALLINT NOT NULL,
    type TEXT NOT NULL,
    contract_id BIGINT NOT NULL UNIQUE REFERENCES evm_client.contracts (id)
);

INSERT INTO evm_client.contracts (chain_id, name, address, contract_type, implementation_address)
VALUES
    (1, 'USD Coin', '0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48', 'erc20', NULL),
    (1, 'Tether USD', '0xdac17f958d2ee523a2206206994597c13d831ec7', 'erc20', NULL);

INSERT INTO evm_client.tokens (symbol, decimals, type, contract_id)
SELECT 'USDC', 6, 'stablecoin', id
FROM evm_client.contracts
WHERE chain_id = 1 AND address = '0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48';

INSERT INTO evm_client.tokens (symbol, decimals, type, contract_id)
SELECT 'USDT', 6, 'stablecoin', id
FROM evm_client.contracts
WHERE chain_id = 1 AND address = '0xdac17f958d2ee523a2206206994597c13d831ec7';
