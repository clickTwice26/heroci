package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/archive"
	"github.com/clickTwice26/heroci/internal/glob"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

// Caches: before a job's steps, each `cache:` whose key files are
// unchanged is unpacked into the workspace; after the job succeeds, each
// one that was not found is packed. A cache is an optimisation only: any
// error is logged and the job goes on as if there were no cache.

// cacheUnused is how long a cache entry may go unused before it is
// deleted.
const cacheUnused = 7 * 24 * time.Hour

const cacheVersion = "hero-cache-v1"

// cacheEntry is one `cache:` of a job, with its key worked out.
type cacheEntry struct {
	cache pipeline.Cache
	file  string // the archive, in the cache directory
	hit   bool
}

// restoreCaches unpacks the job's caches that exist and returns them all,
// for saveCaches.
func restoreCaches(job *pipeline.Job, opts Options) []cacheEntry {
	if opts.CacheDir == "" || len(job.Cache) == 0 {
		return nil
	}
	var entries []cacheEntry
	for _, c := range job.Cache {
		key, err := cacheKey(job, c, opts.Dir)
		if err != nil {
			opts.Log.Printf(job.ID, "! cache %v: cannot read its key files: %v", c.Paths, err)
			continue
		}
		e := cacheEntry{cache: c, file: filepath.Join(opts.CacheDir, key+".tar.gz")}
		e.hit = unpackCache(e.file, opts.Dir) == nil
		if e.hit {
			opts.Log.Printf(job.ID, "✓ cache restored: %s", strings.Join(c.Paths, ", "))
			now := time.Now()
			_ = os.Chtimes(e.file, now, now) // still in use
		}
		entries = append(entries, e)
	}
	return entries
}

func unpackCache(file, dir string) error {
	f, err := os.Open(file) //nolint:gosec // inside the cache directory, named by a hash
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return archive.Unpack(f, dir)
}

// saveCaches packs the caches that were not restored. Call it only after
// the job succeeded, so a broken build never poisons the cache.
func saveCaches(job *pipeline.Job, entries []cacheEntry, opts Options) {
	saved := false
	for _, e := range entries {
		if e.hit {
			continue
		}
		missing, err := packCache(e, opts.Dir)
		switch {
		case err != nil:
			opts.Log.Printf(job.ID, "! cache %s not saved: %v", strings.Join(e.cache.Paths, ", "), err)
		case len(missing) == len(e.cache.Paths):
			opts.Log.Printf(job.ID, "! cache not saved: none of %s exists", strings.Join(e.cache.Paths, ", "))
		default:
			opts.Log.Printf(job.ID, "✓ cache saved: %s", strings.Join(e.cache.Paths, ", "))
			saved = true
		}
	}
	if saved {
		pruneCache(opts.CacheDir, time.Now().Add(-cacheUnused))
	}
}

// packCache writes the archive under a temporary name and renames it, so
// a crash never leaves half an archive under the real name.
func packCache(e cacheEntry, dir string) (missing []string, err error) {
	if err := os.MkdirAll(filepath.Dir(e.file), 0o750); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(e.file), ".tmp-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	missing, err = archive.Pack(tmp, dir, e.cache.Paths)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil || len(missing) == len(e.cache.Paths) {
		return missing, err
	}
	return missing, os.Rename(tmp.Name(), e.file)
}

// cacheKey hashes what a cache depends on: its paths, the content of the
// key files, the matrix values and the platform.
func cacheKey(job *pipeline.Job, c pipeline.Cache, dir string) (string, error) {
	h := sha256.New()
	field := func(v string) { fmt.Fprintf(h, "%d:%s\n", len(v), v) }
	field(cacheVersion)
	field(runtime.GOOS + "/" + runtime.GOARCH)
	for _, p := range c.Paths {
		field("path " + p)
	}
	for _, k := range slices.Sorted(maps.Keys(job.Matrix)) {
		field("matrix " + k + "=" + job.Matrix[k])
	}
	files, err := glob.Files(dir, c.Key)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", errors.New("no file matches " + strings.Join(c.Key, ", "))
	}
	for _, name := range files {
		sum, err := fileSum(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return "", err
		}
		field(name)
		field(sum)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// pruneCache deletes archives not used since before.
func pruneCache(dir string, before time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && info.Mode().IsRegular() && info.ModTime().Before(before) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
