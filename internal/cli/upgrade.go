package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/upgrade"
)

const defaultReleases = "https://github.com/clickTwice26/heroci/releases"

// runUpgrade upgrades hero on the server it runs on, with sudo.
func runUpgrade(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("upgrade")
	configPath := fs.String("config", server.DefaultConfigPath, "path to server.yml")
	version := fs.String("version", "latest", "release to install, e.g. v0.2.0")
	binary := fs.String("binary", "", "install this hero binary instead of downloading a release (you vouch for it)")
	rollback := fs.Bool("rollback", false, "put the previous binary back (/usr/local/bin/hero.previous)")
	target := fs.String("target", "/usr/local/bin/hero", "the installed hero")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	data, err := os.ReadFile(*configPath)
	if err != nil {
		return errcode.Wrap(errcode.ServerConfig, err, "read %s", *configPath)
	}
	cfg, err := server.ParseLoose(data)
	if err != nil {
		return err
	}
	plan := upgrade.Plan{
		Binary: *binary, Target: *target,
		DBPath: filepath.Join(cfg.DataDir, "hero.db"), BackupDir: filepath.Join(cfg.DataDir, "backups"),
		Stop:  func(ctx context.Context) error { return systemctl(ctx, "stop") },
		Start: func(ctx context.Context) error { return systemctl(ctx, "start") },
		Healthy: func(ctx context.Context, v string) error {
			return waitForServer(ctx, app, server.SocketPath(cfg.DataDir), v)
		},
		Logf: func(format string, args ...any) { fmt.Fprintf(app.Stdout, format+"\n", args...) },
	}
	if *rollback {
		v, err := upgrade.Rollback(ctx, plan)
		if err == nil {
			fmt.Fprintf(app.Stdout, "hero %s runs again\n", v)
		}
		return err
	}
	if plan.Binary == "" {
		dir, err := os.MkdirTemp(filepath.Dir(*target), ".hero-upgrade-")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		base := firstNonEmpty(app.env("HERO_RELEASES_URL"), defaultReleases)
		if plan.Binary, err = fetchRelease(ctx, app.ReleaseKey, base, *version, dir); err != nil {
			return err
		}
	}
	v, err := upgrade.Apply(ctx, plan)
	if err == nil {
		fmt.Fprintf(app.Stdout, "hero %s runs. Upgrade hero on your computer too, to the same version.\n", v)
	}
	return err
}

// fetchRelease downloads this platform's binary of a release into dir and
// checks its signature. It returns the binary's path.
func fetchRelease(ctx context.Context, key, base, version, dir string) (string, error) {
	url := base + "/download/" + version + "/"
	if version == "latest" {
		url = base + "/latest/download/"
	}
	name := upgrade.AssetName(runtime.GOOS, runtime.GOARCH)
	files := map[string][]byte{}
	for _, f := range []string{upgrade.SumsFile, upgrade.SigFile, name} {
		data, err := download(ctx, url+f)
		if err != nil {
			return "", errcode.Wrap(errcode.Upgrade, err, "download %s %s", version, f)
		}
		files[f] = data
	}
	if err := upgrade.Verify(key, files[upgrade.SumsFile], files[upgrade.SigFile], name, files[name]); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	return path, os.WriteFile(path, files[name], 0o700) //nolint:gosec // a verified executable
}

func download(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256<<20))
}

func systemctl(ctx context.Context, action string) error {
	out, err := exec.CommandContext(ctx, "systemctl", action, "hero").CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s hero: %w: %s", action, err, out)
	}
	return nil
}

// waitForServer waits up to a minute for hero serve to answer as version.
func waitForServer(ctx context.Context, app *App, socket, version string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var last error
	for {
		client, err := (&remoteFlags{server: "unix:" + socket}).connect(ctx, app)
		if err == nil {
			var hello server.Hello
			err = client.Call(ctx, "hello", nil, &hello)
			_ = client.Close()
			if err == nil && hello.Version == version {
				return nil
			}
			if err == nil {
				err = fmt.Errorf("hero serve answers as %s", hello.Version)
			}
		}
		last = err
		select {
		case <-ctx.Done():
			return fmt.Errorf("no answer from hero serve %s within a minute: %w", version, last)
		case <-time.After(time.Second):
		}
	}
}
