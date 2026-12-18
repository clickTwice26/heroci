//go:build unix

package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/pipeline"
)

// cacheJob installs "deps/" only when it is missing, counting installs.
func cacheJob(counter string) *pipeline.Job {
	return &pipeline.Job{
		ID: "build", Name: "build", Timeout: 10 * time.Second,
		Cache: []pipeline.Cache{{Key: []string{"lock.txt"}, Paths: []string{"deps"}}},
		Steps: []pipeline.Step{{
			Name: "install", Timeout: 10 * time.Second,
			Run: "test -f deps/lib || { mkdir -p deps && cat lock.txt > deps/lib && echo x >> " + counter + "; }",
		}},
	}
}

// freshWorkspace is a new checkout with lock.txt, as each server run has.
func freshWorkspace(t *testing.T, lock string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lock.txt"), []byte(lock), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCacheRestoredInFreshWorkspace(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.CacheDir = t.TempDir()
	counter := filepath.Join(t.TempDir(), "installs")
	job := cacheJob(counter)

	for _, lock := range []string{"v1", "v1", "v2"} {
		opts.Dir = freshWorkspace(t, lock)
		if status, err := runJob(context.Background(), job, opts); status != Success {
			t.Fatalf("status = %s, %v\n%s", status, err, out.String())
		}
		got, _ := os.ReadFile(filepath.Join(opts.Dir, "deps", "lib"))
		if string(got) != lock {
			t.Errorf("deps/lib = %q, want %q", got, lock)
		}
	}
	if n := runs(t, counter); n != 2 {
		t.Errorf("installed %d times, want 2 (v1, then v2)\n%s", n, out.String())
	}
	if !strings.Contains(out.String(), "cache restored: deps") {
		t.Errorf("log does not show the restore:\n%s", out.String())
	}
}

func TestCacheNotSavedWhenJobFails(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.CacheDir = t.TempDir()
	job := cacheJob(filepath.Join(t.TempDir(), "installs"))
	job.Steps[0].Run += " && exit 1"
	opts.Dir = freshWorkspace(t, "v1")
	_, _ = runJob(context.Background(), job, opts)
	if entries, _ := os.ReadDir(opts.CacheDir); len(entries) != 0 {
		t.Errorf("a failed job saved its cache: %v", entries)
	}
}

func TestPruneCache(t *testing.T) {
	dir := t.TempDir()
	old, recent := filepath.Join(dir, "old.tar.gz"), filepath.Join(dir, "new.tar.gz")
	for _, f := range []string{old, recent} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-30 * 24 * time.Hour)
	_ = os.Chtimes(old, long, long)
	pruneCache(dir, time.Now().Add(-cacheUnused))
	if _, err := os.Stat(old); err == nil {
		t.Error("unused entry kept")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Error("recent entry deleted")
	}
}

func TestReadOnlyCacheIsNeverSaved(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.CacheDir, opts.CacheReadOnly = t.TempDir(), true
	opts.Dir = freshWorkspace(t, "v1")
	if status, _ := runJob(context.Background(), cacheJob(filepath.Join(t.TempDir(), "n")), opts); status != Success {
		t.Fatal("job failed")
	}
	if entries, _ := os.ReadDir(opts.CacheDir); len(entries) != 0 {
		t.Errorf("read-only cache saved: %v", entries)
	}
}

func TestArtifactsKeptByWhen(t *testing.T) {
	for _, tt := range []struct {
		when, run string
		kept      bool
	}{
		{"success", "true", true},
		{"success", "false", false},
		{"failure", "false", true},
		{"always", "false", true},
	} {
		var out bytes.Buffer
		opts := testOptions(t, &out)
		opts.ArtifactDir = t.TempDir()
		job := &pipeline.Job{ID: "build", Name: "build", Timeout: 10 * time.Second,
			Artifacts: &pipeline.Artifacts{Paths: []string{"out.txt"}, When: tt.when, Retention: time.Hour},
			Steps:     []pipeline.Step{step("make", "echo hi > out.txt; "+tt.run)}}
		Run(context.Background(), &pipeline.Plan{Jobs: []*pipeline.Job{job}}, opts)
		_, err := os.Stat(filepath.Join(opts.ArtifactDir, "build.tar.gz"))
		if (err == nil) != tt.kept {
			t.Errorf("when=%s, step %s: kept=%v, want %v\n%s", tt.when, tt.run, err == nil, tt.kept, out.String())
		}
	}
}
