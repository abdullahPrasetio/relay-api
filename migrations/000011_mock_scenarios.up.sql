-- 000011_mock_scenarios: dynamic responses for a mock endpoint.
--
-- A scenario overrides its endpoint's status/headers/body when its conditions
-- match the incoming request. `evaluation_mode` decides how a scenario is
-- picked: `auto` walks the ordered scenarios and uses the first match, falling
-- back to the default scenario and then to the endpoint itself; `manual` pins
-- `active_scenario_id`, so a test can force one variant from the UI.

CREATE TABLE IF NOT EXISTS mock_scenarios (
    id               UUID        NOT NULL,
    mock_id          UUID        NOT NULL REFERENCES mock_endpoints(id) ON DELETE CASCADE,
    name             TEXT        NOT NULL,
    status_code      INT         NOT NULL DEFAULT 200,
    response_headers JSONB       NOT NULL DEFAULT '{}'::jsonb,
    response_body    TEXT        NOT NULL DEFAULT '',
    conditions       JSONB       NOT NULL DEFAULT '[]'::jsonb,
    is_default       BOOLEAN     NOT NULL DEFAULT FALSE,
    order_index      INT         NOT NULL DEFAULT 0,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT mock_scenarios_status_range CHECK (status_code BETWEEN 100 AND 599),
    CONSTRAINT mock_scenarios_name_unique UNIQUE (mock_id, name)
);

-- Auto mode walks scenarios in this order.
CREATE INDEX IF NOT EXISTS idx_mock_scenarios_mock_order
    ON mock_scenarios (mock_id, order_index, created_at);

ALTER TABLE mock_endpoints
    ADD COLUMN IF NOT EXISTS evaluation_mode VARCHAR(20) NOT NULL DEFAULT 'auto',
    ADD COLUMN IF NOT EXISTS active_scenario_id UUID NULL
        REFERENCES mock_scenarios(id) ON DELETE SET NULL;

ALTER TABLE mock_endpoints
    ADD CONSTRAINT mock_endpoints_evaluation_mode_check
    CHECK (evaluation_mode IN ('auto', 'manual'));
