-- 000013_refresh_token_families: recognise reuse of refresh tokens issued before
-- tokens carried their session id.
--
-- New refresh tokens embed the session they belong to, so any superseded one
-- identifies its family without being stored. Older tokens are plain random
-- strings; this one-off snapshot keeps the hashes still known for live sessions.
-- Nothing is added later, so the table can be dropped once those sessions have
-- outlived JWT_REFRESH_TTL.
CREATE TABLE legacy_refresh_tokens (
    token_hash TEXT NOT NULL,
    session_id UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    PRIMARY KEY (token_hash)
);

CREATE INDEX idx_legacy_refresh_tokens_session_id ON legacy_refresh_tokens (session_id);

INSERT INTO legacy_refresh_tokens (token_hash, session_id)
SELECT refresh_hash, id FROM sessions WHERE revoked_at IS NULL
UNION
SELECT prev_hash, id FROM sessions WHERE revoked_at IS NULL AND prev_hash IS NOT NULL
ON CONFLICT (token_hash) DO NOTHING;
