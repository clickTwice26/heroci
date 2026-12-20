package deploy

import (
	"context"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
)

// cloudRunProvider deploys to a Google Cloud Run service that already
// exists. Cloud Run keeps every revision, so each release becomes a
// revision named after it, and going live or back only moves the traffic.
type cloudRunProvider struct {
	cfg config.CloudRun
	sh  shell
	bin string // gcloud
}

func newCloudRunProvider(c *config.Deploy, sh shell) *cloudRunProvider {
	return &cloudRunProvider{cfg: *c.CloudRun, sh: sh, bin: "gcloud"}
}

// gcloud is `gcloud run <args>` for the service's project and region.
func (p *cloudRunProvider) gcloud(args ...string) []string {
	argv := append([]string{p.bin, "run"}, args...)
	argv = append(argv, "--region", p.cfg.Region, "--quiet")
	if p.cfg.Project != "" {
		argv = append(argv, "--project", p.cfg.Project)
	}
	return argv
}

// revision is the name Cloud Run gives a release's revision.
func (p *cloudRunProvider) revision(id string) string { return p.cfg.Service + "-" + id }

// Prepare creates the release's revision without traffic. Cloud Run
// starts it and fails here if it does not listen on its port.
func (p *cloudRunProvider) Prepare(ctx context.Context, r Release) (string, error) {
	// Cloud Run refuses a revision name twice, so look for one made before
	// a crash. If looking fails, creating it says what is wrong.
	if _, err := p.sh.output(ctx, p.gcloud("revisions", "describe", p.revision(r.ID), "--format", "value(metadata.name)")...); err == nil {
		return r.Source, nil
	}
	return r.Source, p.sh.exec(ctx, "", p.gcloud("deploy", p.cfg.Service,
		"--image", releaseImage(p.cfg.Image, r), "--revision-suffix", r.ID, "--no-traffic")...)
}

func (p *cloudRunProvider) Activate(ctx context.Context, r Release) error {
	return p.route(ctx, r.ID)
}

func (p *cloudRunProvider) Rollback(ctx context.Context, to Release) error {
	return p.route(ctx, to.ID)
}

// route sends all traffic to a release's revision.
func (p *cloudRunProvider) route(ctx context.Context, id string) error {
	return p.sh.exec(ctx, "", p.gcloud("services", "update-traffic", p.cfg.Service, "--to-revisions", p.revision(id)+"=100")...)
}

// Cleanup does nothing: an idle revision costs nothing, and Cloud Run
// removes the oldest ones itself.
func (p *cloudRunProvider) Cleanup(context.Context, []string) error { return nil }

// releaseImage is the image a job pushed for the release's commit.
func releaseImage(image string, r Release) string {
	return strings.ReplaceAll(image, config.SHAVar, r.SHA)
}
