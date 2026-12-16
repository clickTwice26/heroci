-- When the scheduler last checked a repository's on.schedule. Times it
-- would have fired after checked_at, up to now, are still to be run.
CREATE TABLE schedule_checks (
    repo       TEXT    PRIMARY KEY,
    checked_at INTEGER NOT NULL   -- Unix milliseconds
);
