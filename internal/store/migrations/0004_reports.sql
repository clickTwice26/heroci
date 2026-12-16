-- The outbox: runs whose state GitHub has not been told yet. A row is
-- written in the same transaction as the state change, so no change is
-- ever lost, and delivered later with retries, so a GitHub outage never
-- slows or fails a run.
--
-- A row means "send this run's current state", not "send this event": a
-- run has at most one pending row, and later changes only bump version.
CREATE TABLE reports (
    id         INTEGER PRIMARY KEY,
    run_id     INTEGER NOT NULL REFERENCES runs (id),
    version    INTEGER NOT NULL DEFAULT 1,     -- bumped by each change while pending
    attempts   INTEGER NOT NULL DEFAULT 0,
    next_at    INTEGER NOT NULL,               -- not before this time
    created_at INTEGER NOT NULL,
    done_at    INTEGER NOT NULL DEFAULT 0,     -- 0 = pending
    error      TEXT    NOT NULL DEFAULT ''     -- last delivery error
);

CREATE UNIQUE INDEX reports_one_pending ON reports (run_id) WHERE done_at = 0;
CREATE INDEX reports_due ON reports (next_at) WHERE done_at = 0;

-- The GitHub check run that shows each run, once created.
CREATE TABLE github_checks (
    run_id   INTEGER PRIMARY KEY REFERENCES runs (id),
    check_id INTEGER NOT NULL
);
