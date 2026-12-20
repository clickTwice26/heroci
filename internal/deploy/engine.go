package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/store"
)

// Defaults for settings hero.yml and server.yml may leave out.
const (
	defaultTimeout     = 30 * time.Minute
	defaultKeep        = 5
	defaultMaxFailures = 3
	rollbackTimeout    = 10 * time.Minute
	defaultLockPoll    = 2 * time.Second
)

// Journal steps, in order.
const (
	stepPrepare  = "prepare"
	stepMigrate  = "migrate"
	stepActivate = "activate"
	stepVerify   = "verify"
	stepRollback = "rollback"
)

// Engine runs deploys.
type Engine struct {
	DB          *store.DB
	Env         []string // environment for deploy commands; never the daemon's own
	MaxFailures int      // circuit breaker: automatic deploys pause after this many failures in a row
	// StateDir keeps what providers need to roll back without a checkout
	// (rendered manifests, compose files), one folder per environment.
	StateDir string

	lockPoll time.Duration // how often to look whether the deploy lock is free; tests shorten it
}

// Request is one deploy to do.
type Request struct {
	RunID          int64
	Repo, Env, SHA string
	Source         string // checkout of the repository at SHA
	Config         *config.Deploy
	Auto           bool // started by a push, not a person: the circuit breaker applies
	// Secrets are the values of Config.Secrets, given to every deploy
	// command (and a command health check) as environment variables.
	Secrets map[string]string
}

// env is the environment of the request's deploy commands.
func (e *Engine) env(req Request) []string {
	env := append([]string(nil), e.Env...)
	for _, name := range req.Config.Secrets {
		env = append(env, name+"="+req.Secrets[name])
	}
	return env
}

// Outcome is how a deploy ended.
type Outcome struct {
	DeployID int64
	State    string // a store.Deploy* state
	Reason   string // why it failed, rolled back or was skipped
}

// OK reports whether the run should count the deploy as fine.
func (o Outcome) OK() bool {
	return o.State == store.DeploySuccess || o.State == store.DeploySkipped
}

// Deploy runs one deploy and records it. It returns an error only when
// the deploy could not be recorded; a deploy that failed is an Outcome.
func (e *Engine) Deploy(ctx context.Context, req Request, log *runner.Log) (Outcome, error) {
	prefix := "deploy:" + req.Env
	n := store.NewDeploy{RunID: req.RunID, Repo: req.Repo, Env: req.Env, SHA: req.SHA}
	settings, err := json.Marshal(req.Config)
	if err != nil {
		return Outcome{}, err
	}
	n.Config = string(settings)

	d, skip, err := e.start(ctx, req, n, log, prefix)
	if err != nil || skip != "" {
		if err != nil {
			return Outcome{}, err
		}
		log.Printf(prefix, "skipped: %s", skip)
		id, err := e.DB.SkipDeploy(ctx, n, skip)
		return Outcome{DeployID: id, State: store.DeploySkipped, Reason: skip}, err
	}

	log.Printf(prefix, "deploy %d: release %s of %s", d.ID, d.Release, req.SHA)
	env := e.env(req)
	j := &job{engine: e, deploy: d, log: log, prefix: prefix, env: env,
		provider: newProvider(req.Config, shell{env: env, out: log.Writer(prefix)}, e.stateDir(req.Repo, req.Env))}
	state, reason := j.run(ctx, req)

	// Record the outcome even if ctx is done: the lock must be released.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := e.DB.FinishDeploy(recordCtx, d.ID, state, reason); err != nil {
		return Outcome{}, err
	}
	log.Printf(prefix, "deploy %d %s %s", d.ID, state, reason)
	return Outcome{DeployID: d.ID, State: state, Reason: reason}, nil
}

// start checks the environment's controls and takes its deploy lock,
// waiting while another deploy holds it. It returns a reason instead of a
// deploy when this deploy must not happen.
func (e *Engine) start(ctx context.Context, req Request, n store.NewDeploy, log *runner.Log, prefix string) (store.Deploy, string, error) {
	waiting := false
	for {
		env, err := e.DB.Environment(ctx, req.Repo, req.Env)
		if err != nil {
			return store.Deploy{}, "", err
		}
		if reason := e.blocked(ctx, req, env); reason != "" {
			return store.Deploy{}, reason, nil
		}
		d, err := e.DB.StartDeploy(ctx, n)
		if !errors.Is(err, store.ErrDeployLocked) {
			return d, "", err
		}
		if !waiting {
			log.Printf(prefix, "waiting for the running deploy of %s to finish", req.Env)
			waiting = true
		}
		poll := e.lockPoll
		if poll == 0 {
			poll = defaultLockPoll
		}
		if err := sleep(ctx, poll); err != nil {
			return store.Deploy{}, "", err
		}
	}
}

// blocked returns why a deploy must not start, or "".
func (e *Engine) blocked(ctx context.Context, req Request, env store.Environment) string {
	switch {
	case env.Frozen:
		return fmt.Sprintf("%s is frozen (%s); `hero unfreeze` allows deploys again", req.Env, env.FrozenReason)
	case req.Auto && env.FailuresInRow >= e.maxFailures():
		return fmt.Sprintf("automatic deploys to %s are paused after %d failed deploys in a row; `hero unfreeze` resumes them",
			req.Env, env.FailuresInRow)
	}
	// A newer run that already deployed here makes this one obsolete:
	// deploying it now would replace newer code with older code.
	latest, err := e.DB.ListDeploys(ctx, store.DeployFilter{Repo: req.Repo, Env: req.Env, State: store.DeploySuccess, Limit: 1})
	if err == nil && len(latest) == 1 && latest[0].RunID > req.RunID {
		return fmt.Sprintf("superseded: run %d already deployed newer code", latest[0].RunID)
	}
	return ""
}

func (e *Engine) maxFailures() int {
	if e.MaxFailures > 0 {
		return e.MaxFailures
	}
	return defaultMaxFailures
}

// stateDir is the environment's own folder under StateDir.
func (e *Engine) stateDir(repo, env string) string {
	if e.StateDir == "" {
		return ""
	}
	return filepath.Join(e.StateDir, url.PathEscape(repo), env)
}

func newProvider(c *config.Deploy, sh shell, state string) Provider {
	p := newBaseProvider(c, sh, state)
	if c.Strategy != nil {
		if sp, ok := p.(slotProvider); ok {
			return newStrategyProvider(c, sp, sh, state)
		}
	}
	return p
}

func newBaseProvider(c *config.Deploy, sh shell, state string) Provider {
	keep := c.Keep
	if keep <= 0 {
		keep = defaultKeep
	}
	switch c.Provider {
	case config.ProviderScript:
		return &scriptProvider{script: *c.Script, sh: sh}
	case config.ProviderSSH:
		return newSSHProvider(c, sh, keep)
	case config.ProviderDocker:
		return newDockerProvider(c, sh, keep)
	case config.ProviderCompose:
		return newComposeProvider(c, sh, state, keep)
	case config.ProviderK8s:
		return newKubernetesProvider(c, sh, state, keep)
	case config.ProviderHelm:
		return newHelmProvider(c, sh, state, keep)
	case config.ProviderNomad:
		return newNomadProvider(c, sh, state, keep)
	case config.ProviderCloudRun:
		return newCloudRunProvider(c, sh)
	case config.ProviderECS:
		return newECSProvider(c, sh, state, keep)
	case config.ProviderPlugin:
		return newPluginProvider(c, sh, state)
	}
	return &releaseProvider{to: c.To, files: c.Files, restart: c.Restart, keep: keep, sh: sh}
}
