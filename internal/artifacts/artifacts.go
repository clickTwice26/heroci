package artifacts

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/archive"
)

// Info describes one job's artifacts.
type Info struct {
	Job     string    `json:"job"`               // job ID, e.g. "build[os=linux]"
	Paths   []string  `json:"paths"`             // what was asked for
	Missing []string  `json:"missing,omitempty"` // asked for, but not there
	Size    int64     `json:"size"`              // bytes of the .tar.gz
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

// RunDir is where the artifacts of one run are kept.
func RunDir(root string, runID int64) string {
	return filepath.Join(root, strconv.FormatInt(runID, 10))
}

// fileName turns a job ID, which may hold "[", "=" or "/", into a safe
// file name.
func fileName(job string) string {
	return url.PathEscape(job)
}

// Save packs paths (relative to workspace) as job's artifacts in dir.
func Save(dir, workspace, job string, paths []string, keep time.Duration) (Info, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Info{}, err
	}
	base := filepath.Join(dir, fileName(job))
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return Info{}, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	missing, err := archive.Pack(tmp, workspace, paths)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Info{}, err
	}
	if len(missing) == len(paths) {
		return Info{}, fmt.Errorf("none of %s exists", strings.Join(paths, ", "))
	}
	stat, err := os.Stat(tmp.Name())
	if err != nil {
		return Info{}, err
	}
	if err := os.Rename(tmp.Name(), base+".tar.gz"); err != nil {
		return Info{}, err
	}
	now := time.Now().UTC()
	info := Info{Job: job, Paths: paths, Missing: missing, Size: stat.Size(), Created: now, Expires: now.Add(keep)}
	return info, writeInfo(base+".json", info)
}

func writeInfo(path string, info Info) error {
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// List returns the artifacts of a run, sorted by job. A run without any
// has none, not an error.
func List(dir string) ([]Info, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var infos []Info
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := readInfo(filepath.Join(dir, e.Name()))
		if err != nil {
			continue // half-written or damaged: not listed
		}
		infos = append(infos, info)
	}
	slices.SortFunc(infos, func(a, b Info) int { return strings.Compare(a.Job, b.Job) })
	return infos, nil
}

func readInfo(path string) (Info, error) {
	data, err := os.ReadFile(path) //nolint:gosec // inside the artifacts directory
	if err != nil {
		return Info{}, err
	}
	var info Info
	return info, json.Unmarshal(data, &info)
}

// Open opens the archive of job's artifacts in dir.
func Open(dir, job string) (io.ReadCloser, Info, error) {
	base := filepath.Join(dir, fileName(job))
	info, err := readInfo(base + ".json")
	if err != nil {
		return nil, Info{}, fmt.Errorf("no artifacts for job %q", job)
	}
	f, err := os.Open(base + ".tar.gz") //nolint:gosec // inside the artifacts directory, name escaped
	if err != nil {
		return nil, Info{}, err
	}
	return f, info, nil
}

// Prune deletes artifacts that expired before now, and run folders left
// empty. It returns how many it deleted.
func Prune(root string, now time.Time) (int, error) {
	runs, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, run := range runs {
		dir := filepath.Join(root, run.Name())
		infos, _ := List(dir)
		for _, info := range infos {
			if info.Expires.Before(now) {
				base := filepath.Join(dir, fileName(info.Job))
				_ = os.Remove(base + ".json") // first, so a half-deleted pair is never listed
				_ = os.Remove(base + ".tar.gz")
				deleted++
			}
		}
		_ = os.Remove(dir) // only succeeds when empty
	}
	return deleted, nil
}
