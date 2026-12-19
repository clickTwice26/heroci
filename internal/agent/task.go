package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/clickTwice26/heroci/internal/agentapi"
	"github.com/clickTwice26/heroci/internal/archive"
	"github.com/clickTwice26/heroci/internal/runner"
	"github.com/clickTwice26/heroci/internal/secrets"
)

// runTask runs one job: fetch the checkout, run it while streaming the
// log, send the artifact files and the result. The checkout is removed.
func (a *Agent) runTask(ctx context.Context, client *http.Client, url string, t *agentapi.Task) {
	a.Logger.Info("job started", "task", t.ID, "run", t.RunID, "repo", t.Repo, "job", t.Job.ID)
	dir := filepath.Join(a.WorkDir, t.ID)
	defer func() { _ = os.RemoveAll(dir) }()

	jobCtx, stop := context.WithCancel(ctx)
	defer stop()
	logs := &logPoster{client: client, url: url + agentapi.LogPath + t.ID, stop: stop}
	go logs.loop(jobCtx)

	log := runner.NewLog(logs)
	log.Mask(secrets.NewMasker(slices.Collect(maps.Values(t.Secrets))).Mask)
	result := a.execute(jobCtx, client, url, t, dir, log)
	logs.flush(context.WithoutCancel(ctx))

	if ctx.Err() != nil {
		result = agentapi.Result{Status: runner.Cancelled, Error: "the agent is stopping"}
	}
	send := context.WithoutCancel(ctx)
	if result.Status != runner.Cancelled && t.Job.Artifacts != nil {
		if err := a.sendArtifacts(send, client, url+agentapi.ArtifactsPath+t.ID, dir, t.Job.Artifacts.Paths); err != nil {
			a.Logger.Warn("cannot send artifacts", "task", t.ID, "err", err)
		}
	}
	body, _ := json.Marshal(result)
	if err := post(send, client, url+agentapi.ResultPath+t.ID, "application/json", bytes.NewReader(body)); err != nil {
		a.Logger.Warn("cannot send the result", "task", t.ID, "err", err)
	}
	a.Logger.Info("job finished", "task", t.ID, "status", result.Status)
}

func (a *Agent) execute(ctx context.Context, client *http.Client, url string, t *agentapi.Task, dir string, log *runner.Log) agentapi.Result {
	if err := a.fetchSource(ctx, client, url+agentapi.SourcePath+t.ID, dir); err != nil {
		log.Printf(t.Job.ID, "✗ cannot fetch the checkout: %v", err)
		return agentapi.Result{Status: runner.Failed, Error: err.Error()}
	}
	status, outputs, err := runner.RunJob(ctx, &t.Job, runner.Options{
		Dir: dir, Env: a.Env, Info: t.Info, Event: t.Event, Log: log, Grace: a.Grace,
		Secrets: t.Secrets, Inputs: t.Inputs, Engine: a.Engine,
		ActionsDir: filepath.Join(a.Dir, "actions"), Repo: t.Repo, RunID: t.RunID, JobEnv: t.Env,
	})
	r := agentapi.Result{Status: status, Outputs: outputs}
	if err != nil {
		r.Error = err.Error()
	}
	return r
}

func (a *Agent) fetchSource(ctx context.Context, client *http.Client, url, dir string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("source: %s", resp.Status)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return archive.Unpack(resp.Body, dir)
}

// sendArtifacts streams the artifact files to the server, which keeps
// them as for a job it ran itself.
func (a *Agent) sendArtifacts(ctx context.Context, client *http.Client, url, dir string, paths []string) error {
	pr, pw := io.Pipe()
	go func() {
		_, err := archive.Pack(pw, dir, paths)
		_ = pw.CloseWithError(err)
	}()
	return post(ctx, client, url, "application/gzip", pr)
}

func post(ctx context.Context, client *http.Client, url, contentType string, body io.Reader) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s", resp.Status)
	}
	return nil
}

// logPoster collects log lines and posts them every second, and at
// least every agentapi.Heartbeat, so the server knows the agent is
// alive. A 410 or 404 answer means the job was cancelled (or the server
// restarted and forgot it): it calls stop.
type logPoster struct {
	client *http.Client
	url    string
	stop   func()

	mu  sync.Mutex
	buf bytes.Buffer
}

func (p *logPoster) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.Write(b)
}

func (p *logPoster) loop(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			p.mu.Lock()
			empty := p.buf.Len() == 0
			p.mu.Unlock()
			if empty && time.Since(last) < agentapi.Heartbeat {
				continue
			}
			p.flush(ctx)
			last = time.Now()
		}
	}
}

// flush posts what is buffered (possibly nothing, as a heartbeat).
func (p *logPoster) flush(ctx context.Context) {
	p.mu.Lock()
	text := p.buf.String()
	p.buf.Reset()
	p.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader([]byte(text)))
	if err != nil {
		return
	}
	resp, err := p.client.Do(req)
	if err != nil {
		// Keep the text for the next post; the server waits LostAfter.
		p.mu.Lock()
		rest := p.buf.String()
		p.buf.Reset()
		p.buf.WriteString(text + rest)
		p.mu.Unlock()
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound {
		p.stop()
	}
}
