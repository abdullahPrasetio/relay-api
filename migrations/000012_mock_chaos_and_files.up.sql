-- 000012_mock_chaos_and_files: fault injection and binary responses.
--
-- `delay_max_ms` turns the fixed delay into a uniform random range, so a
-- caller's timeout handling is exercised rather than a constant sleep.
-- `error_rate`/`error_status_code` inject a synthetic failure for that share of
-- requests. Scenario `response_type=file` returns a base64 payload with a
-- guessed content type instead of the text body.

ALTER TABLE mock_endpoints
    ADD COLUMN IF NOT EXISTS delay_max_ms INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS error_rate INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS error_status_code INT NOT NULL DEFAULT 500;

ALTER TABLE mock_endpoints
    ADD CONSTRAINT mock_endpoints_delay_max_range CHECK (delay_max_ms BETWEEN 0 AND 10000),
    ADD CONSTRAINT mock_endpoints_error_rate_range CHECK (error_rate BETWEEN 0 AND 100),
    ADD CONSTRAINT mock_endpoints_error_status_range CHECK (error_status_code BETWEEN 400 AND 599),
    ADD CONSTRAINT mock_endpoints_delay_order CHECK (delay_max_ms = 0 OR delay_max_ms >= delay_ms);

ALTER TABLE mock_scenarios
    ADD COLUMN IF NOT EXISTS response_type VARCHAR(20) NOT NULL DEFAULT 'text',
    ADD COLUMN IF NOT EXISTS file_name TEXT NULL,
    ADD COLUMN IF NOT EXISTS file_base64 TEXT NULL;

ALTER TABLE mock_scenarios
    ADD CONSTRAINT mock_scenarios_response_type_check CHECK (response_type IN ('text', 'file')),
    ADD CONSTRAINT mock_scenarios_file_check CHECK (
        (response_type = 'text' AND file_base64 IS NULL)
        OR (response_type = 'file' AND file_base64 IS NOT NULL)
    );
