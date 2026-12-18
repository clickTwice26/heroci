package deploy

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
)

// nomadProvider runs a Nomad job. The job file is filled in once, in
// Prepare, and kept, so rolling back runs exactly what ran before.
type nomadProvider struct {
	cfg   config.Nomad
	state string
	keep  int
	sh    shell
	bin   string // nomad
}

func newNomadProvider(c *config.Deploy, sh shell, state string, keep int) *nomadProvider {
	return &nomadProvider{cfg: *c.Nomad, state: state, keep: keep, sh: sh, bin: "nomad"}
}

// jobFile is the saved job file of a release; it keeps the extension, so
// a .json job stays JSON.
func (p *nomadProvider) jobFile(dir string) string {
	return filepath.Join(dir, "job"+filepath.Ext(p.cfg.Job))
}

// nomad is `nomad job <sub>` with the flags, for a job file.
func (p *nomadProvider) nomad(sub, file string) []string {
	argv := []string{p.bin, "job", sub}
	if p.cfg.Namespace != "" {
		argv = append(argv, "-namespace", p.cfg.Namespace)
	}
	if p.cfg.Region != "" {
		argv = append(argv, "-region", p.cfg.Region)
	}
	if filepath.Ext(file) == ".json" {
		argv = append(argv, "-json")
	}
	return append(argv, file)
}

// Prepare fills in and keeps the job file, then has Nomad validate it.
func (p *nomadProvider) Prepare(ctx context.Context, r Release) (string, error) {
	err := saveRelease(p.state, r.ID, func(tmp string) error {
		root, err := os.OpenRoot(r.Source) // never reads outside the repository
		if err != nil {
			return err
		}
		defer func() { _ = root.Close() }()
		job, err := root.ReadFile(filepath.Clean(p.cfg.Job))
		if err != nil {
			return err
		}
		fill := strings.NewReplacer("${HERO_RELEASE}", r.ID, "${HERO_SHA}", r.SHA)
		return os.WriteFile(p.jobFile(tmp), []byte(fill.Replace(string(job))), 0o600) //nolint:gosec // our own folder; Ext has no separator
	})
	if err != nil {
		return "", err
	}
	return r.Source, p.sh.exec(ctx, "", p.nomad("validate", p.jobFile(filepath.Join(p.state, r.ID)))...)
}

// Activate runs the job; nomad waits for the deployment and fails if it
// does.
func (p *nomadProvider) Activate(ctx context.Context, r Release) error {
	return p.run(ctx, r.ID)
}

func (p *nomadProvider) Rollback(ctx context.Context, to Release) error {
	return p.run(ctx, to.ID)
}

func (p *nomadProvider) run(ctx context.Context, id string) error {
	dir, err := savedDir(p.state, id)
	if err != nil {
		return err
	}
	return p.sh.exec(ctx, "", p.nomad("run", p.jobFile(dir))...)
}

// Cleanup removes the job files of old releases, never those in keep.
func (p *nomadProvider) Cleanup(_ context.Context, keep []string) error {
	return cleanupSaved(p.state, p.keep, keep)
}
