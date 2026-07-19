ALTER TABLE evm_client.blocks
    ADD CONSTRAINT blocks_chain_id_block_number_key UNIQUE (chain_id, block_number);
