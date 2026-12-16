package support

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/store"
)

// Source says where the server's files are.
type Source struct {
	ConfigPath  string
	HeroVersion string
	// Journal returns the end of hero serve's log. Default: journalctl.
	Journal func(ctx context.Context) ([]byte, error)
}

// file is one member of the bundle.
type file struct {
	name string
	data []byte
}

// Write writes a bundle to out and returns the names of its files. A part
// that cannot be gathered becomes a file saying why, so a broken server
// still gets a bundle.
func Write(ctx context.Context, src Source, out io.Writer) ([]string, error) {
	if src.Journal == nil {
		src.Journal = journal
	}
	cfgData, cfgErr := os.ReadFile(src.ConfigPath)
	cfg, parseErr := server.ParseLoose(cfgData)
	if cfgErr == nil && parseErr != nil {
		cfgErr = parseErr
	}

	mask := masker(ctx, cfg, cfgErr)
	files := []file{
		{"version.txt", fmt.Appendf(nil, "hero %s\n%s %s/%s\nbundle made %s\n", src.HeroVersion, runtime.Version(), runtime.GOOS, runtime.GOARCH, time.Now().UTC().Format(time.RFC3339))},
		jsonFile("doctor.json", server.Doctor(ctx, src.ConfigPath)),
	}
	if cfgErr != nil {
		files = append(files, file{"server.yml.error.txt", []byte(cfgErr.Error() + "\n")})
	} else {
		files = append(files, file{"server.yml", cfgData}, file{"data-dir.txt", listing(cfg.DataDir)}, runsFile(ctx, cfg))
	}
	if log, err := src.Journal(ctx); err != nil {
		files = append(files, file{"hero-serve.log.error.txt", []byte(err.Error() + "\n")})
	} else {
		files = append(files, file{"hero-serve.log", log})
	}

	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	var names []string
	for _, f := range files {
		data := []byte(maskLines(mask, string(f.data)))
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o600, Size: int64(len(data)), ModTime: time.Now()}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, err
		}
		names = append(names, f.name)
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return names, gz.Close()
}

// masker hides every secret value the server holds. What it cannot read
// (no key, no permission) it cannot hide, but such a value cannot be in
// heroci's own output either: masking is a second line of defence.
func masker(ctx context.Context, cfg *server.Config, cfgErr error) *secrets.Masker {
	if cfgErr != nil {
		return nil
	}
	var values []string
	for _, path := range cfg.KeyFiles() {
		if data, err := os.ReadFile(path); err == nil { //nolint:gosec // files server.yml names
			values = append(values, strings.TrimSpace(string(data)))
		}
	}
	values = append(values, sealedValues(ctx, cfg)...)
	return secrets.NewMasker(values)
}

func sealedValues(ctx context.Context, cfg *server.Config) []string {
	key, err := secrets.LoadKey(cfg.SecretsKeyFile)
	if err != nil {
		return nil
	}
	db, err := store.OpenReadOnly(ctx, filepath.Join(cfg.DataDir, "hero.db"))
	if err != nil {
		return nil
	}
	defer func() { _ = db.Close() }()
	list, err := db.Secrets(ctx, "")
	if err != nil {
		return nil
	}
	var values []string
	for _, s := range list {
		sealed, err := db.SealedSecrets(ctx, s.Repo, []string{s.Name})
		if err != nil {
			continue
		}
		if value, err := key.Open(s.Repo, s.Name, sealed[s.Name]); err == nil {
			values = append(values, string(value))
		}
	}
	return values
}

func maskLines(m *secrets.Masker, text string) string {
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		lines[i] = m.Mask(line)
	}
	return strings.Join(lines, "")
}

func jsonFile(name string, v any) file {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return file{name + ".error.txt", []byte(err.Error())}
	}
	return file{name, append(data, '\n')}
}

// runsFile lists the recent runs: their states and errors show what
// went wrong, and when.
func runsFile(ctx context.Context, cfg *server.Config) file {
	db, err := store.OpenReadOnly(ctx, filepath.Join(cfg.DataDir, "hero.db"))
	if err != nil {
		return file{"runs.error.txt", []byte(err.Error() + "\n")}
	}
	defer func() { _ = db.Close() }()
	runs, err := db.ListRuns(ctx, store.RunFilter{Limit: 50})
	if err != nil {
		return file{"runs.error.txt", []byte(err.Error() + "\n")}
	}
	return jsonFile("runs.json", runs)
}

// listing names the files at the top of the data directory and in its
// backups, with sizes and modes: not their contents.
func listing(dir string) []byte {
	var b strings.Builder
	for _, d := range []string{dir, filepath.Join(dir, "backups")} {
		entries, err := os.ReadDir(d)
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", d, err)
			continue
		}
		fmt.Fprintf(&b, "%s:\n", d)
		for _, e := range entries {
			info, err := e.Info()
			if err != nil {
				continue
			}
			fmt.Fprintf(&b, "  %v %12d %s %s\n", info.Mode(), size(info), info.ModTime().UTC().Format(time.DateTime), e.Name())
		}
	}
	return []byte(b.String())
}

func size(info fs.FileInfo) int64 {
	if info.IsDir() {
		return 0
	}
	return info.Size()
}

// journal reads the last lines hero serve logged under systemd.
func journal(ctx context.Context) ([]byte, error) {
	if _, err := exec.LookPath("journalctl"); err != nil {
		return nil, fmt.Errorf("journalctl not found: add hero serve's log by hand if it is elsewhere")
	}
	out, err := exec.CommandContext(ctx, "journalctl", "--unit", "hero", "--lines", "2000", "--no-pager", "--output", "short-iso").Output()
	if err != nil {
		return nil, fmt.Errorf("journalctl: %w (run hero support-bundle with sudo, or as a member of systemd-journal)", err)
	}
	return out, nil
}
