package deploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clickTwice26/heroci/internal/archive"
	"github.com/clickTwice26/heroci/internal/config"
)

const (
	defaultCheckTimeout = 60 * time.Second
	checkInterval       = 2 * time.Second
	sshParallel         = 8 // hosts prepared at the same time
)

// sshProvider is the release provider on other hosts: each host keeps
// <to>/releases/<id> and a current symlink, switched with an atomic
// rename. Hosts switch batch by batch; a host whose check fails rolls
// every host back.
type sshProvider struct {
	hosts        []string
	batch        int
	check        string
	checkTimeout time.Duration
	to           string
	files        []string
	restart      string
	keep         int
	sh           shell
	bin          string // the ssh program; tests replace it
}

func newSSHProvider(c *config.Deploy, sh shell, keep int) *sshProvider {
	if sh.out != nil {
		sh.out = &lockedWriter{w: sh.out} // hosts run in parallel
	}
	p := &sshProvider{hosts: c.SSH.Hosts, batch: c.SSH.Batch, check: c.SSH.Check,
		checkTimeout: time.Duration(c.SSH.CheckTimeout), to: c.To, files: c.Files, restart: c.Restart, keep: keep, sh: sh,
		bin: "ssh"}
	if p.checkTimeout <= 0 {
		p.checkTimeout = defaultCheckTimeout
	}
	if p.batch <= 0 || p.batch > len(p.hosts) {
		p.batch = len(p.hosts)
	}
	return p
}

// Prepare packs the release files once and unpacks them on every host.
// Migrations run on the server, in the checkout.
func (p *sshProvider) Prepare(ctx context.Context, r Release) (string, error) {
	var tarball bytes.Buffer
	missing, err := archive.Pack(&tarball, r.Source, p.files)
	if err != nil {
		return "", err
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("not in the repository: %s", strings.Join(missing, ", "))
	}
	dir := quote(p.to + "/releases/" + r.ID)
	script := "set -e; d=" + dir + `; [ -d "$d" ] && exit 0; rm -rf "$d.partial"; mkdir -p "$d.partial"; ` +
		`tar -xzf - -C "$d.partial"; mv "$d.partial" "$d"`
	err = p.eachHost(ctx, p.hosts, sshParallel, func(host string) error {
		return p.ssh(ctx, host, bytes.NewReader(tarball.Bytes()), script)
	})
	return r.Source, err
}

// Activate switches the hosts batch by batch, checking each host after
// its switch. It stops at the first failure; the engine then rolls back.
func (p *sshProvider) Activate(ctx context.Context, r Release) error {
	for start := 0; start < len(p.hosts); start += p.batch {
		batch := p.hosts[start:min(start+p.batch, len(p.hosts))]
		err := p.eachHost(ctx, batch, len(batch), func(host string) error {
			if err := p.ssh(ctx, host, nil, p.switchScript(r.ID, false)); err != nil {
				return err
			}
			return p.waitHealthy(ctx, host)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Rollback switches every host back at once: speed matters more than
// batches when the new release is broken. A host that never had the new
// release switches to what it already runs.
func (p *sshProvider) Rollback(ctx context.Context, to Release) error {
	return p.eachHost(ctx, p.hosts, len(p.hosts), func(host string) error {
		return p.ssh(ctx, host, nil, p.switchScript(to.ID, true))
	})
}

// switchScript points current at a release and restarts the app.
func (p *sshProvider) switchScript(id string, mustExist bool) string {
	s := "set -e; cd " + quote(p.to) + "; "
	if mustExist {
		s += "[ -d " + quote("releases/"+id) + " ] || { echo 'release " + id + " is gone' >&2; exit 1; }; "
	}
	// Renaming over a symlink to a folder needs mv -T (GNU, BusyBox) or
	// mv -h (BSD, macOS); without either, mv would move current.next into
	// that folder. BSD mv rejects -T, so it falls through to -h.
	s += "ln -sfn " + quote("releases/"+id) + " current.next; " +
		"mv -T current.next current 2>/dev/null || mv -h current.next current"
	if p.restart != "" {
		s += "; " + p.restart
	}
	return s
}

// waitHealthy runs the check on host until it passes or times out.
func (p *sshProvider) waitHealthy(ctx context.Context, host string) error {
	if p.check == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, p.checkTimeout)
	defer cancel()
	for {
		err := p.ssh(ctx, host, nil, "cd "+quote(p.to+"/current")+" && "+p.check)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: check did not pass within %s: %w", host, p.checkTimeout, err)
		case <-time.After(checkInterval):
		}
	}
}

// Cleanup removes old releases on every host, never those in keep.
func (p *sshProvider) Cleanup(ctx context.Context, keep []string) error {
	script := "cd " + quote(p.to+"/releases") + " && ls -1 | grep -v '\\.partial$' | sort -r | tail -n +" + strconv.Itoa(p.keep+1)
	for _, id := range keep {
		if id != "" {
			script += " | grep -vxF " + quote(id)
		}
	}
	script += ` | while IFS= read -r d; do rm -rf -- "$d"; done`
	return p.eachHost(ctx, p.hosts, sshParallel, func(host string) error {
		return p.ssh(ctx, host, nil, script)
	})
}

// ssh runs a shell script on host. BatchMode never asks for a password,
// and StrictHostKeyChecking only talks to hosts already in known_hosts.
func (p *sshProvider) ssh(ctx context.Context, host string, stdin *bytes.Reader, script string) error {
	args := []string{p.bin, "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=15"}
	if h, port, ok := strings.Cut(host, ":"); ok {
		host = h
		args = append(args, "-p", port)
	}
	args = append(args, host, script)
	var err error
	if stdin != nil {
		err = p.sh.execWith(ctx, stdin, "", nil, args...)
	} else {
		err = p.sh.exec(ctx, "", args...)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", host, err)
	}
	return nil
}

// eachHost runs fn for hosts, at most parallel at a time, and joins the
// errors.
func (p *sshProvider) eachHost(ctx context.Context, hosts []string, parallel int, fn func(host string) error) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	slots := make(chan struct{}, max(parallel, 1))
	for _, host := range hosts {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			if err := fn(host); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil && len(errs) == 0 {
		return ctx.Err()
	}
	return errors.Join(errs...)
}

// lockedWriter lets several commands share one log.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// quote makes s one word for a POSIX shell.
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
