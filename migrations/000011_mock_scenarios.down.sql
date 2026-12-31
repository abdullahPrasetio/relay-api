-- Revert 000011_mock_scenarios.
ALTER TABLE mock_endpoints DROP CONSTRAINT IF EXISTS mock_endpoints_evaluation_mode_check;
ALTER TABLE mock_endpoints
    DROP COLUMN IF EXISTS active_scenario_id,
    DROP COLUMN IF EXISTS evaluation_mode;

DROP INDEX IF EXISTS idx_mock_scenarios_mock_order;
DROP TABLE IF EXISTS mock_scenarios;
