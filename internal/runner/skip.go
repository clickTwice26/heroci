package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/clickTwice26/heroci/internal/glob"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

// Step skipping: a step with `inputs:` is skipped when its fingerprint
// (the command, its env and the content of every matching file) is the
// one recorded at its last success. Any doubt means the step runs: a
// fingerprint that cannot be computed or read is never a reason to skip.

// fingerprintVersion changes whenever what goes into a fingerprint does,
// so records from older binaries never match.
const fingerprintVersion = "hero-skip-v1"

// skipper reads and writes the fingerprints of one run's steps.
// A nil skipper never skips.
type skipper struct{ dir string }

func newSkipper(dir string) *skipper {
	if dir == "" {
		return nil
	}
	return &skipper{dir: dir}
}

// fingerprint hashes everything a step's result depends on. Secret values
// are left out on purpose: they must not reach the disk in any form.
func (s *skipper) fingerprint(job *pipeline.Job, step *pipeline.Step, workspace string) (string, error) {
	h := sha256.New()
	field := func(v string) { fmt.Fprintf(h, "%d:%s\n", len(v), v) }

	field(fingerprintVersion)
	field(step.Run)
	field(job.WorkingDir)
	field(step.WorkingDir)
	env := map[string]string{}
	maps.Copy(env, job.Env)
	maps.Copy(env, step.Env)
	for _, key := range slices.Sorted(maps.Keys(env)) {
		field(key + "=" + env[key])
	}

	files, err := glob.Files(workspace, step.Inputs)
	if err != nil {
		return "", err
	}
	for _, name := range files {
		sum, err := fileSum(filepath.Join(workspace, filepath.FromSlash(name)))
		if err != nil {
			return "", err
		}
		field(name)
		field(sum)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// fileSum hashes a file's content, or a symlink's target.
func fileSum(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "link:%s", target)
		return hex.EncodeToString(h.Sum(nil)), nil
	}
	f, err := os.Open(path) //nolint:gosec // a file of the workspace the step runs in
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// record is where the last successful fingerprint of a step is kept: one
// file per job ID (matrix included) and step position.
func (s *skipper) record(job *pipeline.Job, index int) string {
	key := sha256.Sum256([]byte(job.ID + "\x00" + strconv.Itoa(index)))
	return filepath.Join(s.dir, hex.EncodeToString(key[:16]))
}

// unchanged reports whether fp is the step's last successful fingerprint.
func (s *skipper) unchanged(job *pipeline.Job, index int, fp string) bool {
	last, err := os.ReadFile(s.record(job, index))
	return err == nil && string(last) == fp
}

// remember records a successful fingerprint, atomically.
func (s *skipper) remember(job *pipeline.Job, index int, fp string) error {
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.WriteString(fp); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.record(job, index))
}

// forget removes a step's record, so a failed step runs again next time
// even if its inputs go back to what they were at the last success.
func (s *skipper) forget(job *pipeline.Job, index int) {
	_ = os.Remove(s.record(job, index))
}
