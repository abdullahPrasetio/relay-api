-- 000010_mock_server: workspace-scoped mock endpoints and their hit log.
--
-- A mock endpoint is defined from the Relay UI (bearer-authenticated CRUD) and
-- served by the public /mock/<workspaceId>/<path> route, so any other server
-- can call the stub without the desktop app running.
--
-- `path` stores the mock path as the caller writes it ("/orders/{id}"); the
-- public URL is /mock/<workspaceId> + path. Matching prefers an exact path and
-- falls back to `{name}` segments.

CREATE TABLE IF NOT EXISTS mock_endpoints (
    id               UUID        NOT NULL,
    workspace_id     TEXT        NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name             TEXT        NOT NULL,
    method           VARCHAR(10) NOT NULL,
    path             TEXT        NOT NULL,
    status_code      INT         NOT NULL DEFAULT 200,
    response_headers JSONB       NOT NULL DEFAULT '{}'::jsonb,
    response_body    TEXT        NOT NULL DEFAULT '',
    delay_ms         INT         NOT NULL DEFAULT 0,
    enabled          BOOLEAN     NOT NULL DEFAULT TRUE,
    created_by       UUID        NOT NULL REFERENCES users(id),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT mock_endpoints_status_range CHECK (status_code BETWEEN 100 AND 599),
    CONSTRAINT mock_endpoints_delay_range CHECK (delay_ms BETWEEN 0 AND 10000),
    CONSTRAINT mock_endpoints_path_prefix CHECK (path LIKE '/%')
);

-- One mock per method+path: the public route must be deterministic.
CREATE UNIQUE INDEX IF NOT EXISTS idx_mock_endpoints_lookup
    ON mock_endpoints (workspace_id, method, path);

-- Candidates for the public route: enabled mocks of one method, oldest first.
CREATE INDEX IF NOT EXISTS idx_mock_endpoints_workspace_method
    ON mock_endpoints (workspace_id, method, enabled);

CREATE TABLE IF NOT EXISTS mock_request_logs (
    id           BIGSERIAL   NOT NULL,
    workspace_id TEXT        NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    endpoint_id  UUID        NULL REFERENCES mock_endpoints(id) ON DELETE SET NULL,
    method       TEXT        NOT NULL,
    path         TEXT        NOT NULL,
    matched      BOOLEAN     NOT NULL DEFAULT FALSE,
    status_code  INT         NOT NULL DEFAULT 0,
    latency_ms   INT         NOT NULL DEFAULT 0,
    remote_ip    TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id)
);

-- Logs are always read per workspace, newest first.
CREATE INDEX IF NOT EXISTS idx_mock_request_logs_workspace_time
    ON mock_request_logs (workspace_id, created_at DESC, id DESC);
