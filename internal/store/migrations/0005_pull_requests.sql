-- Pull request runs: ref is the PR's head branch, base the branch it
-- would merge into (what on.pull_request.branches matches, as on GitHub).
ALTER TABLE runs ADD COLUMN base TEXT NOT NULL DEFAULT '';
ALTER TABLE runs ADD COLUMN pr   INTEGER NOT NULL DEFAULT 0;   -- PR number; 0 if not a PR run
