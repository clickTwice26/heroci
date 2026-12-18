package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/store"
)

// Recover finishes deploys that were running when heroci stopped (crash,
// kill -9, power loss). It must run at startup, before any new deploy.
//
// The journal says what may have happened: a deploy that never reached
// activate changed nothing users see and is marked failed; one that did
// is rolled back to the environment's last good release.
// Commands' output goes to out.
func (e *Engine) Recover(ctx context.Context, out io.Writer, logger *slog.Logger) error {
	running, err := e.DB.ListDeploys(ctx, store.DeployFilter{State: store.DeployRunning, Limit: 500})
	if err != nil {
		return err
	}
	for _, d := range running {
		state, reason := e.recoverOne(ctx, d, out)
		if err := e.DB.FinishDeploy(ctx, d.ID, state, reason); err != nil {
			return fmt.Errorf("recover deploy %d: %w", d.ID, err)
		}
		logger.Warn("recovered interrupted deploy", "deploy", d.ID, "repo", d.Repo, "env", d.Env, "outcome", state, "reason", reason)
	}
	return nil
}

func (e *Engine) recoverOne(ctx context.Context, d store.Deploy, out io.Writer) (state, reason string) {
	steps, err := e.DB.DeploySteps(ctx, d.ID)
	if err != nil {
		return store.DeployFailed, "heroci stopped during the deploy, and its journal could not be read: " + err.Error()
	}
	if !slices.Contains(steps, stepActivate) {
		return store.DeployFailed, "heroci stopped before the release went live; nothing was changed"
	}
	var settings config.Deploy
	if err := json.Unmarshal([]byte(d.Config), &settings); err != nil || settings.Provider == "" {
		return store.DeployFailed, "heroci stopped after the release went live, and its settings are unreadable, so it was not rolled back"
	}
	ctx, cancel := context.WithTimeout(ctx, rollbackTimeout)
	defer cancel()
	p := newProvider(&settings, shell{env: e.Env, out: out}, e.stateDir(d.Repo, d.Env))
	return rollbackTo(ctx, e.DB, d, p, "heroci stopped while the release was going live")
}
