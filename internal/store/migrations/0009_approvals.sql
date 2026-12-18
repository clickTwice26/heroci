-- Approvals: a person's yes or no before a deploy that asks for one.
-- One row per run and environment, so a decision survives a restart:
-- when the run is retried, it finds the decision already made.
CREATE TABLE approvals (
    id           INTEGER PRIMARY KEY,
    run_id       INTEGER NOT NULL REFERENCES runs (id),
    repo         TEXT    NOT NULL,
    env          TEXT    NOT NULL,
    sha          TEXT    NOT NULL,
    state        TEXT    NOT NULL,             -- pending, approved, rejected, expired, cancelled
    requested_at INTEGER NOT NULL,
    decided_at   INTEGER NOT NULL DEFAULT 0,
    decided_by   TEXT    NOT NULL DEFAULT '',  -- "cli:<user>", or "hero" for expired/cancelled
    reason       TEXT    NOT NULL DEFAULT '',
    UNIQUE (run_id, env)
);

CREATE INDEX approvals_by_state ON approvals (state, id);
