-- Add configurable max_rows_per_sync limit on registered external data sources
ALTER TABLE bronze.registered_sources
    ADD COLUMN IF NOT EXISTS max_rows_per_sync INTEGER DEFAULT NULL;
