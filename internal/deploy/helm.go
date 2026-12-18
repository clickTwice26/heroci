package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
)

const revisionFile = "revision"

// helmProvider runs helm upgrade --install. Helm keeps every revision, so
// heroci only keeps which revision each release became, and rolls back
// with helm rollback.
type helmProvider struct {
	cfg   config.Helm
	state string
	keep  int
	sh    shell
	bin   string // helm
}

func newHelmProvider(c *config.Deploy, sh shell, state string, keep int) *helmProvider {
	p := &helmProvider{cfg: *c.Helm, state: state, keep: keep, sh: sh, bin: "helm"}
	if p.cfg.Timeout <= 0 {
		p.cfg.Timeout = config.Duration(defaultWaitTimeout)
	}
	return p
}

// helm is the command line with the context and namespace.
func (p *helmProvider) helm(args ...string) []string {
	argv := []string{p.bin}
	if p.cfg.Context != "" {
		argv = append(argv, "--kube-context", p.cfg.Context)
	}
	if p.cfg.Namespace != "" {
		argv = append(argv, "--namespace", p.cfg.Namespace)
	}
	return append(argv, args...)
}

// upgrade is `helm upgrade --install` for release r.
func (p *helmProvider) upgrade(r Release, extra ...string) []string {
	args := []string{"upgrade", "--install", p.cfg.Release, p.cfg.Chart}
	if p.cfg.Version != "" {
		args = append(args, "--version", p.cfg.Version)
	}
	for _, f := range p.cfg.Values {
		args = append(args, "--values", f)
	}
	fill := strings.NewReplacer("${HERO_RELEASE}", r.ID, "${HERO_SHA}", r.SHA)
	set := map[string]string{"hero.release": r.ID, "hero.sha": r.SHA}
	for k, v := range p.cfg.Set {
		set[k] = fill.Replace(v)
	}
	for _, k := range slices.Sorted(maps.Keys(set)) {
		args = append(args, "--set-string", k+"="+helmEscape(set[k]))
	}
	return p.helm(append(args, extra...)...)
}

// helmEscape keeps a --set value one value: helm splits on commas.
func helmEscape(v string) string {
	return strings.NewReplacer(`\`, `\\`, ",", `\,`).Replace(v)
}

// Prepare has helm render the chart and the cluster check it, changing
// nothing.
func (p *helmProvider) Prepare(ctx context.Context, r Release) (string, error) {
	return r.Source, p.sh.exec(ctx, r.Source, p.upgrade(r, "--dry-run")...)
}

// Activate upgrades, waits for the rollout, and keeps the new revision
// number for a later rollback.
func (p *helmProvider) Activate(ctx context.Context, r Release) error {
	timeout := time.Duration(p.cfg.Timeout).String()
	if err := p.sh.exec(ctx, r.Source, p.upgrade(r, "--wait", "--timeout", timeout)...); err != nil {
		return err
	}
	out, err := p.sh.output(ctx, p.helm("status", p.cfg.Release, "--output", "json")...)
	if err != nil {
		return err
	}
	var status struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		return fmt.Errorf("read the helm revision: %w", err)
	}
	if status.Version == 0 {
		return fmt.Errorf("helm status of %s has no revision", p.cfg.Release)
	}
	return saveRelease(p.state, r.ID, func(tmp string) error {
		return os.WriteFile(filepath.Join(tmp, revisionFile), []byte(strconv.Itoa(status.Version)), 0o600)
	})
}

// Rollback returns to the revision the earlier release became.
func (p *helmProvider) Rollback(ctx context.Context, to Release) error {
	dir, err := savedDir(p.state, to.ID)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, revisionFile)) //nolint:gosec // a file heroci wrote
	if err != nil {
		return err
	}
	rev := strings.TrimSpace(string(data))
	timeout := time.Duration(p.cfg.Timeout).String()
	return p.sh.exec(ctx, "", p.helm("rollback", p.cfg.Release, rev, "--wait", "--timeout", timeout)...)
}

// Cleanup forgets old revisions' numbers; helm's own history limit
// (--history-max) removes the revisions.
func (p *helmProvider) Cleanup(_ context.Context, keep []string) error {
	return cleanupSaved(p.state, p.keep, keep)
}
