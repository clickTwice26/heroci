package deploy

import (
	"context"
	"fmt"
	"time"

	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/store"
)

// job is one running deploy.
type job struct {
	engine   *Engine
	deploy   store.Deploy
	provider Provider
	log      *runner.Log
	prefix   string
	env      []string // for deploy commands: the engine's, plus secrets
}

// run does the steps and returns the final state and why.
func (j *job) run(ctx context.Context, req Request) (state, reason string) {
	timeout := time.Duration(req.Config.Timeout)
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	r := Release{ID: j.deploy.Release, SHA: req.SHA, Source: req.Source}
	release := []string{"HERO_RELEASE=" + r.ID, "HERO_SHA=" + r.SHA, "HERO_ENV=" + req.Env}

	// Before activate, users still see the old release: a failure only
	// means this deploy did not happen.
	dir, err := stepValue(j, ctx, stepPrepare, func() (string, error) { return j.provider.Prepare(ctx, r) })
	if err != nil {
		return store.DeployFailed, "prepare: " + err.Error()
	}
	if req.Config.Migrate != "" {
		err := j.step(ctx, stepMigrate, func() error {
			return shell{env: j.env, out: j.log.Writer(j.prefix)}.run(ctx, req.Config.Migrate, dir, release...)
		})
		if err != nil {
			return store.DeployFailed, "migration failed, the old release stays live: " + err.Error()
		}
	}

	// From activate on, users may see the new release: a failure must
	// switch back.
	if err := j.step(ctx, stepActivate, func() error { return j.provider.Activate(ctx, r) }); err != nil {
		return j.rollback(ctx, "activate: "+err.Error())
	}
	if req.Config.Health != nil {
		err := j.step(ctx, stepVerify, func() error {
			env := append(append([]string(nil), j.env...), release...)
			if u, ok := j.provider.(upstreamer); ok {
				return slotHealthCheck(req.Config.Health, dir, env, u.Upstream()).wait(ctx)
			}
			return newHealthCheck(req.Config.Health, dir, env).wait(ctx)
		})
		if err != nil {
			return j.rollback(ctx, "health check: "+err.Error())
		}
	}

	j.cleanup(ctx, r.ID)
	return store.DeploySuccess, ""
}

// upstreamer is a provider that knows the address the live release
// listens on (strategies); health checks aim ${HERO_UPSTREAM} at it.
type upstreamer interface{ Upstream() string }

// step journals a step, then runs it.
func (j *job) step(ctx context.Context, name string, fn func() error) error {
	if err := j.engine.DB.DeployStep(ctx, j.deploy.ID, name); err != nil {
		return fmt.Errorf("journal: %w", err)
	}
	j.log.Printf(j.prefix, "%s", name)
	return fn()
}

func stepValue[T any](j *job, ctx context.Context, name string, fn func() (T, error)) (T, error) {
	var v T
	err := j.step(ctx, name, func() error {
		var err error
		v, err = fn()
		return err
	})
	return v, err
}

// rollback switches back to the environment's last good release. It runs
// even when ctx is done (a timeout is a reason to roll back).
func (j *job) rollback(ctx context.Context, why string) (state, reason string) {
	j.log.Printf(j.prefix, "failed: %s", why)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()
	state, reason = rollbackTo(ctx, j.engine.DB, j.deploy, j.provider, why)
	j.log.Printf(j.prefix, "%s", reason)
	return state, reason
}

// rollbackTo returns an environment to its last good release. It is also
// used by recovery after a crash.
func rollbackTo(ctx context.Context, db *store.DB, d store.Deploy, p Provider, why string) (state, reason string) {
	env, err := db.Environment(ctx, d.Repo, d.Env)
	if err != nil {
		return store.DeployFailed, fmt.Sprintf("%s; could not read the last good release: %v", why, err)
	}
	if env.LastGoodRelease == "" || env.LastGoodRelease == d.Release {
		return store.DeployFailed, why + "; there is no earlier good release to roll back to, so this release stays live"
	}
	if err := db.DeployStep(ctx, d.ID, stepRollback); err != nil {
		return store.DeployFailed, fmt.Sprintf("%s; journal: %v", why, err)
	}
	if err := p.Rollback(ctx, Release{ID: env.LastGoodRelease, SHA: env.LastGoodSHA}); err != nil {
		return store.DeployFailed, fmt.Sprintf("%s; ROLLBACK FAILED, check the environment: %v", why, err)
	}
	return store.DeployRolledBack, fmt.Sprintf("%s; rolled back to %s", why, env.LastGoodRelease)
}

// cleanup removes old releases, keeping the new one and the previous good
// one. A failed cleanup does not fail the deploy.
func (j *job) cleanup(ctx context.Context, newRelease string) {
	env, err := j.engine.DB.Environment(ctx, j.deploy.Repo, j.deploy.Env)
	if err != nil {
		return
	}
	if err := j.provider.Cleanup(ctx, []string{newRelease, env.LastGoodRelease}); err != nil {
		j.log.Printf(j.prefix, "warning: could not remove old releases: %v", err)
	}
}
