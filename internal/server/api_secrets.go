package server

import (
	"context"
	"encoding/json"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/store"
)

// SecretParams names a secret; Value is set only by "secrets.set". No
// request ever returns a value.
type SecretParams struct {
	Repo  string `json:"repo"`
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
}

// SecretDeleted is the reply to "secrets.delete".
type SecretDeleted struct {
	Deleted bool `json:"deleted"`
}

// handleSecrets answers the secret requests; ok is false for methods it
// does not know.
func (a *api) handleSecrets(ctx context.Context, method string, params json.RawMessage) (result any, ok bool, err error) {
	var p SecretParams
	switch method {
	case "secrets.list", "secrets.set", "secrets.delete":
		if err := decode(params, &p); err != nil {
			return nil, true, err
		}
	default:
		return nil, false, nil
	}
	if _, known := a.cfg.Repos[p.Repo]; !known && (method != "secrets.list" || p.Repo != "") {
		return nil, true, errcode.New(errcode.ServerConfig, "repository %q is not in server.yml", p.Repo)
	}

	switch method {
	case "secrets.list":
		list, err := a.db.Secrets(ctx, p.Repo)
		return list, true, err
	case "secrets.set":
		if err := a.vault.set(ctx, p.Repo, p.Name, []byte(p.Value), rpc.Actor(ctx)); err != nil {
			return nil, true, err
		}
		a.logger.Info("secret set", "repo", p.Repo, "name", p.Name, "by", rpc.Actor(ctx))
		return store.SecretInfo{Repo: p.Repo, Name: p.Name, UpdatedBy: rpc.Actor(ctx)}, true, nil
	default: // secrets.delete
		deleted, err := a.db.DeleteSecret(ctx, p.Repo, p.Name)
		if deleted {
			a.logger.Info("secret deleted", "repo", p.Repo, "name", p.Name, "by", rpc.Actor(ctx))
		}
		return SecretDeleted{Deleted: deleted}, true, err
	}
}
