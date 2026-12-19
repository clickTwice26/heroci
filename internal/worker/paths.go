package worker

import (
	"context"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/pipeline"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/store"
)

// changedPaths applies on.push.paths and on.pull_request.paths. A run
// whose changed files cannot be listed (the first push of a branch, or a
// previous commit the mirror no longer has) runs, as missing a build is
// worse than an extra one; the log says so.
func (d Deps) changedPaths(ctx context.Context, f *config.File, run store.Run, log *runner.Log) (ok bool, reason string) {
	var filter *config.BranchFilter
	var key, from string
	switch run.Event {
	case pipeline.EventPush:
		filter, key, from = f.On.Push, "on.push", run.Before
	case pipeline.EventPullRequest:
		filter, key, from = f.On.PullRequest, "on.pull_request", run.Base
	}
	if filter == nil || len(filter.Paths) == 0 {
		return true, ""
	}
	if strings.Trim(from, "0") == "" {
		log.Printf("hero", "running without %s.paths: a new branch has no previous commit to compare with", key)
		return true, ""
	}
	changed, err := d.Mirrors.ChangedFiles(ctx, run.Repo, from, run.SHA)
	if err != nil {
		log.Printf("hero", "running without %s.paths: %v", key, err)
		return true, ""
	}
	return pipeline.PathsMatch(filter, key, changed)
}
