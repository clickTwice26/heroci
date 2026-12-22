-- Things people may want to hear about. A row is written in the same
-- transaction as the change it describes, so no change goes untold, and
-- sent later, so a slow chat service never slows a run or a deploy.
CREATE TABLE events (
    id         INTEGER PRIMARY KEY,
    kind       TEXT    NOT NULL,              -- run_failed, deploy_succeeded, ...
    run_id     INTEGER NOT NULL REFERENCES runs (id),
    env        TEXT    NOT NULL DEFAULT '',   -- deploys and approvals only
    detail     TEXT    NOT NULL DEFAULT '',   -- why
    created_at INTEGER NOT NULL,
    queued_at  INTEGER NOT NULL DEFAULT 0     -- 0 = not yet turned into notifications
);

CREATE INDEX events_unqueued ON events (id) WHERE queued_at = 0;
CREATE INDEX events_by_run ON events (run_id);

-- The outbox: one event for one channel of server.yml's `notify:`.
CREATE TABLE notifications (
    id       INTEGER PRIMARY KEY,
    event_id INTEGER NOT NULL REFERENCES events (id),
    channel  TEXT    NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    next_at  INTEGER NOT NULL,                -- not before this time
    done_at  INTEGER NOT NULL DEFAULT 0,      -- 0 = pending
    error    TEXT    NOT NULL DEFAULT '',     -- last delivery error; with done_at set: given up
    UNIQUE (event_id, channel)
);

CREATE INDEX notifications_due ON notifications (channel, next_at) WHERE done_at = 0;
