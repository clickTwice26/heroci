package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/proxy"
)

const (
	defaultStepTime = time.Minute
	slotsFile       = "slots.json"
	noSlot          = -1
)

var defaultSteps = []int{10, 50}

// slot is one of the two places a release can run: blue or green.
type slot struct {
	Name string
	Addr string // host:port the release listens on
}

// slotProvider can run a release in a slot, next to the other slot.
type slotProvider interface {
	Provider
	StartSlot(ctx context.Context, r Release, s slot) error
}

// slotState is which release runs in each slot, and which slot gets the
// traffic. It is kept in the environment's state folder, so a rollback
// after a crash knows where the last good release still runs.
type slotState struct {
	Live     int       `json:"live"` // index of the live slot; noSlot before the first deploy
	Releases [2]string `json:"releases"`
}

// strategyProvider wraps a slotProvider for blue_green and canary: the
// new release starts in the idle slot and must pass the health check
// there before any traffic moves. The previous release keeps running in
// the other slot, so rolling back is a proxy switch.
type strategyProvider struct {
	inner    slotProvider
	canary   bool
	slots    [2]slot
	steps    []int
	stepTime time.Duration
	router   proxy.Router
	health   func(dir, upstream string) healthCheck
	state    string
	dir      string // from Prepare, where command health checks run
}

func newStrategyProvider(c *config.Deploy, inner slotProvider, sh shell, state string) *strategyProvider {
	s := c.Strategy
	p := &strategyProvider{
		inner:    inner,
		canary:   s.Type == config.StrategyCanary,
		slots:    [2]slot{{"blue", s.Blue}, {"green", s.Green}},
		steps:    s.Steps,
		stepTime: time.Duration(s.StepTime),
		state:    state,
		health: func(dir, upstream string) healthCheck {
			return slotHealthCheck(c.Health, dir, sh.env, upstream)
		},
	}
	if len(p.steps) == 0 {
		p.steps = defaultSteps
	}
	if p.stepTime <= 0 {
		p.stepTime = defaultStepTime
	}
	router, err := proxy.New(s.Proxy, func(ctx context.Context, command string) error { return sh.run(ctx, command, "") }, sh.out)
	if err != nil {
		router = brokenRouter{err}
	}
	p.router = router
	return p
}

func (p *strategyProvider) Prepare(ctx context.Context, r Release) (string, error) {
	if p.state == "" {
		return "", errors.New("strategies need the server's state folder")
	}
	dir, err := p.inner.Prepare(ctx, r)
	p.dir = dir
	return dir, err
}

// Activate starts r in the idle slot, checks it there, and moves the
// traffic: at once (blue_green) or step by step while watching it
// (canary). An error leaves the traffic on the old slot or partly moved;
// the engine then calls Rollback.
func (p *strategyProvider) Activate(ctx context.Context, r Release) error {
	st, err := p.load()
	if err != nil {
		return err
	}
	idle := 0
	if st.Live != noSlot {
		idle = 1 - st.Live
	}
	next := p.slots[idle]
	if err := p.inner.StartSlot(ctx, r, next); err != nil {
		return err
	}
	st.Releases[idle] = r.ID
	if err := p.save(st); err != nil {
		return err
	}
	check := p.health(p.dir, next.Addr)
	if err := check.wait(ctx); err != nil {
		return fmt.Errorf("%s slot (%s): %w", next.Name, next.Addr, err)
	}
	if p.canary && st.Live != noSlot {
		for _, percent := range p.steps {
			if err := p.route(ctx, st.Live, idle, percent); err != nil {
				return err
			}
			if err := check.watch(ctx, p.stepTime); err != nil {
				return fmt.Errorf("canary at %d%%: %w", percent, err)
			}
		}
	}
	if err := p.route(ctx, st.Live, idle, 100); err != nil {
		return err
	}
	st.Live = idle
	return p.save(st)
}

// route sends percent of the traffic to slot to, the rest to from.
func (p *strategyProvider) route(ctx context.Context, from, to, percent int) error {
	backends := []proxy.Backend{{Name: p.slots[to].Name, Addr: p.slots[to].Addr, Weight: percent}}
	if from != noSlot && percent < 100 {
		backends = append([]proxy.Backend{{Name: p.slots[from].Name, Addr: p.slots[from].Addr, Weight: 100 - percent}}, backends...)
	}
	return p.router.Route(ctx, backends)
}

// Rollback sends all traffic to the slot that runs the earlier release.
// If neither slot runs it any more, it starts it in the slot that does
// not run the live release.
func (p *strategyProvider) Rollback(ctx context.Context, to Release) error {
	st, err := p.load()
	if err != nil {
		return err
	}
	target := slices.Index(st.Releases[:], to.ID)
	if st.Live != noSlot && st.Releases[st.Live] == to.ID {
		target = st.Live
	}
	if target == noSlot {
		target = 0
		if st.Live != noSlot {
			target = 1 - st.Live
		}
		if err := p.inner.StartSlot(ctx, to, p.slots[target]); err != nil {
			return err
		}
		st.Releases[target] = to.ID
		if err := p.save(st); err != nil {
			return err
		}
		if err := p.health("", p.slots[target].Addr).wait(ctx); err != nil {
			return fmt.Errorf("%s slot (%s): %w", p.slots[target].Name, p.slots[target].Addr, err)
		}
	}
	if err := p.route(ctx, noSlot, target, 100); err != nil {
		return err
	}
	st.Live = target
	return p.save(st)
}

// Cleanup keeps what both slots run.
func (p *strategyProvider) Cleanup(ctx context.Context, keep []string) error {
	st, err := p.load()
	if err != nil {
		return err
	}
	return p.inner.Cleanup(ctx, append(slices.Clone(keep), st.Releases[0], st.Releases[1]))
}

// Upstream is the live slot's address: the engine's verify step checks it.
func (p *strategyProvider) Upstream() string {
	st, err := p.load()
	if err != nil || st.Live == noSlot {
		return ""
	}
	return p.slots[st.Live].Addr
}

func (p *strategyProvider) load() (slotState, error) {
	st := slotState{Live: noSlot}
	data, err := os.ReadFile(filepath.Join(p.state, slotsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, fmt.Errorf("read %s: %w", slotsFile, err)
	}
	return st, nil
}

// save writes the slot state in one rename.
func (p *strategyProvider) save(st slotState) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.state, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(p.state, slotsFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(p.state, slotsFile))
}

// brokenRouter reports a proxy that could not be set up.
type brokenRouter struct{ err error }

func (b brokenRouter) Route(context.Context, []proxy.Backend) error { return b.err }
