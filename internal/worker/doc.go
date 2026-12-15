// Package worker executes queued runs on the server.
//
// A worker claims the oldest queued run, fetches the repository into its
// mirror, checks the commit out into a fresh worktree, reads hero.yml from
// that commit, runs the pipeline, writes the log to a file, records the
// final state, and removes the worktree.
//
// Recover runs once at startup, before any worker: runs that were going when
// heroci stopped (crash, kill -9, power loss) are marked interrupted, then
// queued again or failed once they used up their attempts.
package worker
