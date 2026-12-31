-- Revert 000010_mock_server.
DROP INDEX IF EXISTS idx_mock_request_logs_workspace_time;
DROP TABLE IF EXISTS mock_request_logs;

DROP INDEX IF EXISTS idx_mock_endpoints_workspace_method;
DROP INDEX IF EXISTS idx_mock_endpoints_lookup;
DROP TABLE IF EXISTS mock_endpoints;
