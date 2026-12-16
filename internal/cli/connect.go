package cli

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/clickTwice26/heroci/contrib"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/workspace"
)

//go:embed connect.sh
var connectScript string

// connectPlan is what hero connect will do, shown before it does it.
type connectPlan struct {
	target, binary, repo, cloneURL, secretFile string
}

// runConnect installs heroci on a server over SSH: the binary, the hero
// user, keys, server.yml, the systemd unit, and access for the user.
func runConnect(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("connect")
	repo := fs.String("repo", "", "repository to build, owner/name (default: this checkout's origin)")
	cloneURL := fs.String("clone-url", "", "URL the server clones from (default: https://github.com/<repo>.git)")
	binary := fs.String("binary", "", "hero binary for the server (default: this one, if the server is the same OS and CPU)")
	yes := fs.Bool("yes", false, "do not ask before changing the server")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		return errcode.New(errcode.Usage, "give the server, for example: hero connect alice@ci.example.com")
	}
	p := connectPlan{target: args[0], repo: *repo, cloneURL: *cloneURL, binary: *binary}
	if p.repo == "" {
		if p.repo = workspace.OriginRepo(ctx, app.Dir); p.repo == "" {
			return errcode.New(errcode.Usage, "cannot tell the repository from this directory; pass --repo owner/name")
		}
	}
	if !workspace.ValidRepo(p.repo) {
		return errcode.New(errcode.Usage, "--repo %q is not owner/name", p.repo)
	}
	if p.cloneURL == "" {
		p.cloneURL = "https://github.com/" + p.repo + ".git"
	}
	p.secretFile = "/etc/hero/" + strings.ReplaceAll(p.repo, "/", "-") + ".secret"
	ssh := firstNonEmpty(app.env("HERO_SSH"), "ssh")

	platform, err := sshOutput(ctx, ssh, p.target, "uname -sm")
	if err != nil {
		return fmt.Errorf("reach %s: %w", p.target, err)
	}
	if p.binary == "" {
		if p.binary, err = sameBinary(platform); err != nil {
			return err
		}
	}
	p.print(app, platform)
	if !*yes && !confirm(app, "Continue?") {
		return errcode.New(errcode.Usage, "nothing was changed")
	}
	return p.install(ctx, app, ssh)
}

func (p connectPlan) print(app *App, platform string) {
	fmt.Fprintf(app.Stdout, `hero connect will set up %s (%s), using sudo there:
  1. install %s as /usr/local/bin/hero (the previous one is kept as hero.previous)
  2. create the system user hero, /etc/hero and /var/lib/hero
  3. create /etc/hero/secrets.key and the webhook secret %s, if missing
  4. write /etc/hero/server.yml for %s (clone %s), if there is none
  5. install the systemd unit, check the config, and (re)start hero serve
  6. add your user there to the hero group, so this CLI can reach it
`, p.target, platform, p.binary, p.secretFile, p.repo, p.cloneURL)
}

// sameBinary returns this hero, if it runs on the server's platform.
func sameBinary(unameSM string) (string, error) {
	fields := strings.Fields(unameSM)
	arch := map[string]string{"x86_64": "amd64", "aarch64": "arm64", "arm64": "arm64"}
	if len(fields) != 2 || fields[0] != "Linux" {
		return "", errcode.New(errcode.Usage, "the server runs %q; hero connect sets up Linux servers with systemd", unameSM)
	}
	if runtime.GOOS != "linux" || arch[fields[1]] != runtime.GOARCH {
		return "", errcode.New(errcode.Usage, "the server is linux/%s and this hero is %s/%s: pass --binary with a hero built for the server (GOOS=linux GOARCH=%s make build)",
			firstNonEmpty(arch[fields[1]], fields[1]), runtime.GOOS, runtime.GOARCH, firstNonEmpty(arch[fields[1]], fields[1]))
	}
	return os.Executable()
}

func (p connectPlan) install(ctx context.Context, app *App, ssh string) error {
	dir, err := sshOutput(ctx, ssh, p.target, "mktemp -d")
	if err != nil {
		return fmt.Errorf("make a temporary directory on %s: %w", p.target, err)
	}
	defer func() { _, _ = sshOutput(context.WithoutCancel(ctx), ssh, p.target, "rm -rf "+dir) }()

	bin, err := os.Open(p.binary)
	if err != nil {
		return err
	}
	defer func() { _ = bin.Close() }()
	uploads := []struct {
		name string
		data io.Reader
	}{
		{"hero", bin},
		{"install.sh", strings.NewReader(connectScript)},
		{"hero.service", strings.NewReader(contrib.SystemdUnit)},
		{"server.yml", strings.NewReader(p.serverYML())},
	}
	for _, u := range uploads {
		cmd := exec.CommandContext(ctx, ssh, "-T", "-o", "BatchMode=yes", p.target, "cat > "+dir+"/"+u.name)
		cmd.Stdin = u.data
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("upload %s: %w: %s", u.name, err, bytes.TrimSpace(out))
		}
	}

	// -t: sudo may ask for a password, on this terminal.
	fmt.Fprintln(app.Stdout, "Installing:")
	cmd := exec.CommandContext(ctx, ssh, "-t", p.target, "sudo", "sh", dir+"/install.sh", p.secretFile)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = app.Stdin, app.Stdout, app.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("install on %s: %w (it is safe to run hero connect again)", p.target, err)
	}
	fmt.Fprintf(app.Stdout, `
Done. Next:
  1. Put a reverse proxy with TLS in front of 127.0.0.1:8080 (docs/server.md).
  2. Add the webhook on GitHub (docs/server.md, step 5). Its secret:
       ssh %s sudo cat %s
  3. Check everything:  hero doctor --server %s
`, p.target, p.secretFile, p.target)
	return nil
}

func (p connectPlan) serverYML() string {
	return fmt.Sprintf(`# Written by hero connect. See docs/server.md for every setting.
version: 1
listen: 127.0.0.1:8080
data_dir: /var/lib/hero
repos:
  %s:
    clone_url: %q
    webhook_secret_file: %s
`, p.repo, p.cloneURL, p.secretFile)
}

// sshOutput runs one command on the server and returns its output.
func sshOutput(ctx context.Context, ssh, target, command string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, ssh, "-T", "-o", "BatchMode=yes", target, command)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// confirm asks a yes/no question on the terminal; no answer is no.
func confirm(app *App, question string) bool {
	fmt.Fprintf(app.Stdout, "%s [y/N] ", question)
	answer, _ := bufio.NewReader(app.Stdin).ReadString('\n')
	return strings.EqualFold(strings.TrimSpace(answer), "y") || strings.EqualFold(strings.TrimSpace(answer), "yes")
}
