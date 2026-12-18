package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/clickTwice26/heroci/internal/agentapi"
	"github.com/clickTwice26/heroci/internal/container"
)

// retryEvery is the pause after the server could not be reached.
const retryEvery = 10 * time.Second

// Agent runs jobs for a server, one at a time.
type Agent struct {
	Dir     string        // identity directory (Join)
	WorkDir string        // checkouts, one folder per job, removed after
	Env     []string      // base environment of steps, usually worker.SafeEnv()
	Grace   time.Duration // see runner.Command.Grace
	Engine  *container.Engine
	Logger  *slog.Logger
	Now     func() time.Time
}

// Run claims and runs jobs until ctx ends. A job running when ctx ends is
// stopped, and the server is told it was cancelled.
func (a *Agent) Run(ctx context.Context) error {
	creds, err := loadCredentials(a.Dir)
	if err != nil {
		return err
	}
	if a.Now == nil {
		a.Now = time.Now
	}
	client := creds.client()
	a.Logger.Info("hero agent ready", "name", creds.Name, "server", creds.URL, "labels", "as the server knows them")
	for ctx.Err() == nil {
		if err := creds.renewIfDue(ctx, client, a.Now()); err != nil {
			a.Logger.Warn("cannot renew the certificate", "err", err)
		}
		task, err := a.claim(ctx, client, creds.URL)
		switch {
		case ctx.Err() != nil:
		case err != nil:
			a.Logger.Warn("cannot reach the server", "err", err)
			pause(ctx, retryEvery)
		case task != nil:
			a.runTask(ctx, client, creds.URL, task)
		}
	}
	return nil
}

// claim long-polls the server; nil when nothing came in time.
func (a *Agent) claim(ctx context.Context, client *http.Client, url string) (*agentapi.Task, error) {
	ctx, cancel := context.WithTimeout(ctx, agentapi.ClaimWait+15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+agentapi.ClaimPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil, nil
	case http.StatusOK:
		var t agentapi.Task
		return &t, json.NewDecoder(resp.Body).Decode(&t)
	case http.StatusForbidden:
		return nil, fmt.Errorf("%s: this agent was revoked, or its certificate replaced; join it again", resp.Status)
	default:
		return nil, fmt.Errorf("claim: %s", resp.Status)
	}
}

func pause(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
