-- Runs: one pipeline execution for one commit.
-- Times are Unix milliseconds. 0 means "not yet".
CREATE TABLE runs (
    id          INTEGER PRIMARY KEY,
    repo        TEXT    NOT NULL,              -- "owner/name"
    event       TEXT    NOT NULL,              -- "push", "manual", ...
    ref         TEXT    NOT NULL,              -- branch name
    sha         TEXT    NOT NULL,
    state       TEXT    NOT NULL,
    attempt     INTEGER NOT NULL DEFAULT 0,    -- how many times it started
    error       TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    started_at  INTEGER NOT NULL DEFAULT 0,
    finished_at INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX runs_by_state ON runs (state, id);

-- Every state change of a run, oldest first: the audit trail.
CREATE TABLE run_transitions (
    id         INTEGER PRIMARY KEY,
    run_id     INTEGER NOT NULL REFERENCES runs (id),
    from_state TEXT    NOT NULL,
    to_state   TEXT    NOT NULL,
    actor      TEXT    NOT NULL,               -- "webhook", "worker", "recovery", "cli:<user>", ...
    reason     TEXT    NOT NULL DEFAULT '',
    at         INTEGER NOT NULL
);

CREATE INDEX run_transitions_by_run ON run_transitions (run_id, id);
