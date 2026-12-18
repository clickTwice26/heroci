package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"

	"github.com/clickTwice26/heroci/internal/config"
)

// PluginProtocol is the version of the outside provider protocol. A
// plugin gets it in every request and should refuse one it does not know.
const PluginProtocol = 1

// maxPluginAnswer limits what a plugin may print on stdout.
const maxPluginAnswer = 1 << 20

// pluginProvider runs an outside provider, hero-provider-<name>, once per
// call: `hero-provider-<name> <call>` with a pluginRequest on stdin.
// What it writes on stderr goes to the run log; on stdout it may write a
// pluginAnswer. Exit status 0 means the call worked.
type pluginProvider struct {
	bin   string
	with  map[string]any
	state string
	sh    shell
}

// pluginRequest is what a plugin reads on stdin.
type pluginRequest struct {
	Protocol int            `json:"protocol"`
	Call     string         `json:"call"` // prepare, activate, rollback or cleanup
	Release  *pluginRelease `json:"release,omitempty"`
	Keep     []string       `json:"keep,omitempty"`  // cleanup: releases that must stay
	State    string         `json:"state,omitempty"` // a folder the plugin may keep files in
	With     map[string]any `json:"with"`
}

type pluginRelease struct {
	ID     string `json:"id"`
	SHA    string `json:"sha"`
	Source string `json:"source,omitempty"` // checkout; empty on rollback
}

// pluginAnswer is what a plugin may print on stdout. Empty output is a
// valid answer.
type pluginAnswer struct {
	Dir string `json:"dir"` // prepare: where migrations and command health checks run
}

func newPluginProvider(c *config.Deploy, sh shell, state string) *pluginProvider {
	return &pluginProvider{bin: "hero-provider-" + c.Plugin.Name, with: c.Plugin.With, state: state, sh: sh}
}

func (p *pluginProvider) Prepare(ctx context.Context, r Release) (string, error) {
	answer, err := p.call(ctx, "prepare", &r, nil)
	if err != nil {
		return "", err
	}
	if answer.Dir != "" {
		return answer.Dir, nil
	}
	return r.Source, nil
}

func (p *pluginProvider) Activate(ctx context.Context, r Release) error {
	_, err := p.call(ctx, "activate", &r, nil)
	return err
}

func (p *pluginProvider) Rollback(ctx context.Context, to Release) error {
	_, err := p.call(ctx, "rollback", &to, nil)
	return err
}

func (p *pluginProvider) Cleanup(ctx context.Context, keep []string) error {
	_, err := p.call(ctx, "cleanup", nil, keep)
	return err
}

func (p *pluginProvider) call(ctx context.Context, name string, r *Release, keep []string) (pluginAnswer, error) {
	req := pluginRequest{Protocol: PluginProtocol, Call: name, Keep: keep, State: p.state, With: p.with}
	env := p.sh.env
	if r != nil {
		req.Release = &pluginRelease{ID: r.ID, SHA: r.SHA, Source: r.Source}
		env = append(append([]string(nil), env...), releaseEnv(*r)...)
	}
	input, err := json.Marshal(req)
	if err != nil {
		return pluginAnswer{}, err
	}

	if p.state != "" {
		if err := os.MkdirAll(p.state, 0o700); err != nil {
			return pluginAnswer{}, err
		}
	}
	var stdout limitedBuffer
	cmd := exec.CommandContext(ctx, p.bin, name)
	cmd.Env = env
	cmd.Dir = p.state
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout = &stdout
	cmd.Stderr = p.sh.out
	if err := cmd.Run(); err != nil {
		return pluginAnswer{}, fmt.Errorf("%s %s: %w", p.bin, name, err)
	}
	var answer pluginAnswer
	if out := bytes.TrimSpace(stdout.Bytes()); len(out) > 0 {
		if err := json.Unmarshal(out, &answer); err != nil {
			return pluginAnswer{}, fmt.Errorf("%s %s printed something that is not a JSON answer: %w", p.bin, name, err)
		}
	}
	return answer, nil
}

// limitedBuffer keeps the first maxPluginAnswer bytes, so a plugin cannot
// fill the server's memory.
type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := maxPluginAnswer - b.Len(); room < len(p) {
		_, _ = b.Buffer.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return b.Buffer.Write(p)
}
