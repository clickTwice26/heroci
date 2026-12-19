-- on.after: a run started because another repository's run finished
-- records that run, so chains can be shown and bounded.
ALTER TABLE runs ADD COLUMN parent_run INTEGER NOT NULL DEFAULT 0;

-- How far the server has looked for finished runs on a repository's
-- behalf: the last run_transitions id it considered. Transition ids grow
-- in commit order (SQLite has one writer), so nothing is skipped.
CREATE TABLE after_checks (
    repo            TEXT    PRIMARY KEY,
    last_transition INTEGER NOT NULL
);
