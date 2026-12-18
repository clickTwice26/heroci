-- Agents: other machines that run jobs (hero agent). An agent is added
-- with a one-time join token; joining spends the token and gets the agent
-- a short-lived certificate. Revoking takes effect on its next request.
CREATE TABLE agents (
    name          TEXT    PRIMARY KEY,
    labels        TEXT    NOT NULL DEFAULT '',  -- comma-separated, e.g. "linux,arm64"
    state         TEXT    NOT NULL,             -- pending, active, revoked
    token_hash    TEXT    NOT NULL DEFAULT '',  -- sha256 of the join token; '' once spent
    token_expires INTEGER NOT NULL DEFAULT 0,
    cert_serial   TEXT    NOT NULL DEFAULT '',  -- the only certificate accepted
    cert_expires  INTEGER NOT NULL DEFAULT 0,
    last_seen     INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL,
    created_by    TEXT    NOT NULL DEFAULT ''
);
