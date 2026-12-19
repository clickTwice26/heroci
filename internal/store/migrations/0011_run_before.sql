-- The commit a push started from ("before" in GitHub's push event), so a
-- run can tell which files the push changed, for on.push.paths. Empty for
-- other events, and for runs queued before this migration.
ALTER TABLE runs ADD COLUMN before_sha TEXT NOT NULL DEFAULT '';
