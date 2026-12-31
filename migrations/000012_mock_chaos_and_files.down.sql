-- Revert 000012_mock_chaos_and_files.
ALTER TABLE mock_scenarios
    DROP CONSTRAINT IF EXISTS mock_scenarios_file_check,
    DROP CONSTRAINT IF EXISTS mock_scenarios_response_type_check,
    DROP COLUMN IF EXISTS file_base64,
    DROP COLUMN IF EXISTS file_name,
    DROP COLUMN IF EXISTS response_type;

ALTER TABLE mock_endpoints
    DROP CONSTRAINT IF EXISTS mock_endpoints_delay_order,
    DROP CONSTRAINT IF EXISTS mock_endpoints_error_status_range,
    DROP CONSTRAINT IF EXISTS mock_endpoints_error_rate_range,
    DROP CONSTRAINT IF EXISTS mock_endpoints_delay_max_range,
    DROP COLUMN IF EXISTS error_status_code,
    DROP COLUMN IF EXISTS error_rate,
    DROP COLUMN IF EXISTS delay_max_ms;
