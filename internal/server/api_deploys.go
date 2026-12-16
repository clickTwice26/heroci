package server

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/store"
)

// EnvParams names one environment of one repository.
type EnvParams struct {
	Repo   string `json:"repo"`
	Env    string `json:"env"`
	Reason string `json:"reason,omitempty"` // for freeze
}

var envName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// handleDeploys answers the deploy and environment requests; ok is false
// for methods it does not know.
func (a *api) handleDeploys(ctx context.Context, method string, params json.RawMessage) (result any, ok bool, err error) {
	switch method {
	case "deploys.list":
		var f store.DeployFilter
		if err := decode(params, &f); err != nil {
			return nil, true, err
		}
		deploys, err := a.db.ListDeploys(ctx, f)
		return deploys, true, err
	case "environments.list":
		envs, err := a.db.Environments(ctx)
		return envs, true, err
	case "environments.freeze", "environments.unfreeze":
		var p EnvParams
		if err := decode(params, &p); err != nil {
			return nil, true, err
		}
		if err := a.checkEnv(p); err != nil {
			return nil, true, err
		}
		if method == "environments.freeze" {
			if p.Reason == "" {
				p.Reason = "no reason given"
			}
			err = a.db.Freeze(ctx, p.Repo, p.Env, p.Reason)
		} else {
			err = a.db.Unfreeze(ctx, p.Repo, p.Env)
		}
		if err != nil {
			return nil, true, err
		}
		env, err := a.db.Environment(ctx, p.Repo, p.Env)
		return env, true, err
	}
	return nil, false, nil
}

func (a *api) checkEnv(p EnvParams) error {
	if _, ok := a.cfg.Repos[p.Repo]; !ok {
		return errcode.New(errcode.ServerConfig, "repository %q is not in server.yml", p.Repo)
	}
	if !envName.MatchString(p.Env) {
		return errcode.New(errcode.Usage, "%q is not an environment name", p.Env)
	}
	return nil
}
