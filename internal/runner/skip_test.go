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

// skipJob counts its runs in a file outside the workspace, and declares
// src/*.txt as its inputs.
func skipJob(t *testing.T, counter string) *pipeline.Job {
	t.Helper()
	return &pipeline.Job{
		ID: "test", Name: "test", Timeout: 10 * time.Second,
		Steps: []pipeline.Step{{
			Name: "count", Run: "echo x >> " + counter, Timeout: 10 * time.Second,
			Inputs: []string{"src/*.txt"},
		}},
	}
}

func runs(t *testing.T, counter string) int {
	t.Helper()
	data, _ := os.ReadFile(counter)
	return strings.Count(string(data), "x")
}

func TestStepSkippedWhenInputsUnchanged(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.SkipDir = t.TempDir()
	counter := filepath.Join(t.TempDir(), "count")
	job := skipJob(t, counter)
	write := func(content string) {
		if err := os.MkdirAll(filepath.Join(opts.Dir, "src"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(opts.Dir, "src", "a.txt"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("one")
	for range 2 {
		if status, err := runJob(context.Background(), job, opts); status != Success {
			t.Fatalf("status = %s, %v", status, err)
		}
	}
	if n := runs(t, counter); n != 1 {
		t.Fatalf("step ran %d times with unchanged inputs, want 1\n%s", n, out.String())
	}
	if !strings.Contains(out.String(), "inputs unchanged, skipped") {
		t.Errorf("log does not say the step was skipped:\n%s", out.String())
	}

	write("two")
	_, _ = runJob(context.Background(), job, opts)
	if n := runs(t, counter); n != 2 {
		t.Errorf("step ran %d times after its input changed, want 2", n)
	}

	job.Steps[0].Env = map[string]string{"X": "1"}
	_, _ = runJob(context.Background(), job, opts)
	if n := runs(t, counter); n != 3 {
		t.Errorf("step ran %d times after its env changed, want 3", n)
	}
}

func TestFailedStepIsNeverSkipped(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.SkipDir = t.TempDir()
	counter := filepath.Join(t.TempDir(), "count")
	job := skipJob(t, counter)
	job.Steps[0].Run += " && exit 1"

	for range 2 {
		if status, _ := runJob(context.Background(), job, opts); status != Failed {
			t.Fatalf("status = %s, want failed", status)
		}
	}
	if n := runs(t, counter); n != 2 {
		t.Errorf("failing step ran %d times, want 2", n)
	}
}

func TestNoSkipDirMeansNoSkipping(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out) // SkipDir empty
	counter := filepath.Join(t.TempDir(), "count")
	job := skipJob(t, counter)
	for range 2 {
		_, _ = runJob(context.Background(), job, opts)
	}
	if n := runs(t, counter); n != 2 {
		t.Errorf("step ran %d times, want 2", n)
	}
}

func TestReadOnlyNeverRecordsSkips(t *testing.T) {
	var out bytes.Buffer
	opts := testOptions(t, &out)
	opts.SkipDir, opts.CacheReadOnly = t.TempDir(), true
	counter := filepath.Join(t.TempDir(), "count")
	for range 2 {
		_, _ = runJob(context.Background(), skipJob(t, counter), opts)
	}
	if n := runs(t, counter); n != 2 {
		t.Errorf("step ran %d times; a read-only run must not record a skip", n)
	}
}
