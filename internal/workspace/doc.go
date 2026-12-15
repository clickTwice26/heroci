// Package workspace knows about the git checkout a pipeline runs in.
//
// Today it reads facts about a local checkout (commit, branch). On the server
// it will also manage bare mirrors and per-run worktrees.
package workspace
