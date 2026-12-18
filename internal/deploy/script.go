package deploy

import (
	"context"

	"github.com/clickTwice26/heroci/internal/config"
)

// scriptProvider runs the user's own commands for each step, in the
// repository checkout. heroci still provides the lock, journal, health
// check and automatic rollback around them.
type scriptProvider struct {
	script config.Script
	sh     shell
}

func (p *scriptProvider) Prepare(ctx context.Context, r Release) (string, error) {
	return r.Source, p.sh.run(ctx, p.script.Prepare, r.Source, releaseEnv(r)...)
}

func (p *scriptProvider) Activate(ctx context.Context, r Release) error {
	return p.sh.run(ctx, p.script.Activate, r.Source, releaseEnv(r)...)
}

// Rollback runs without a checkout: the rollback script gets the release
// to return to in HERO_RELEASE and HERO_SHA, and must not depend on the
// files of the failed release.
func (p *scriptProvider) Rollback(ctx context.Context, to Release) error {
	return p.sh.run(ctx, p.script.Rollback, "", releaseEnv(to)...)
}

// StartSlot runs activate for a slot: HERO_SLOT and HERO_UPSTREAM say
// where the release must listen. Rollbacks use it too, without a
// checkout.
func (p *scriptProvider) StartSlot(ctx context.Context, r Release, s slot) error {
	return p.sh.run(ctx, p.script.Activate, r.Source, append(releaseEnv(r), "HERO_SLOT="+s.Name, "HERO_UPSTREAM="+s.Addr)...)
}

// Cleanup does nothing: the scripts manage their own releases.
func (p *scriptProvider) Cleanup(context.Context, []string) error { return nil }

func releaseEnv(r Release) []string {
	return []string{"HERO_RELEASE=" + r.ID, "HERO_SHA=" + r.SHA}
}
