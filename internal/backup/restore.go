package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/store"
)

// Target is where to restore.
type Target struct {
	DBPath     string
	ConfigPath string
	// Running reports whether hero serve is running on this data: restoring
	// under it would lose what it writes and confuse its recovery.
	Running func() bool
	// KeyPaths returns where key files may be restored: the files the
	// server config names. It is asked after server.yml is in place. A
	// backup names its key files' paths itself; without this check, a
	// crafted archive restored with sudo could write anywhere.
	KeyPaths func() ([]string, error)
}

// Report says what Restore did, for the person who ran it.
type Report struct {
	Manifest Manifest
	OldDB    string   // where the replaced database was moved; "" if there was none
	Config   string   // what happened to server.yml
	Keys     []string // what happened to each key file
}

// Restore replaces the database at t.DBPath with the one in the archive
// at path. Nothing changes until every file in the archive is checked.
func Restore(ctx context.Context, path string, t Target) (Report, error) {
	if t.Running != nil && t.Running() {
		return Report{}, errcode.New(errcode.Backup, "hero serve is running on %s; stop it first (sudo systemctl stop hero)", filepath.Dir(t.DBPath))
	}
	// Unpack next to the database, so moving it into place is a rename.
	if err := os.MkdirAll(filepath.Dir(t.DBPath), 0o750); err != nil {
		return Report{}, err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(t.DBPath), ".hero-restore-")
	if err != nil {
		return Report{}, fmt.Errorf("temporary directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	m, err := unpack(path, tmp)
	if err != nil {
		return Report{}, err
	}
	newDB := filepath.Join(tmp, dbName)
	if _, err := store.Check(ctx, newDB); err != nil {
		return Report{}, errcode.Wrap(errcode.Backup, err, "the database in %s", path)
	}

	r := Report{Manifest: m}
	if r.OldDB, err = replaceDB(newDB, t.DBPath); err != nil {
		return r, err
	}
	r.Config, err = placeFile(filepath.Join(tmp, configName), t.ConfigPath, 0o640, filepath.Dir(t.DBPath))
	if err != nil {
		return r, err
	}
	var allowed []string
	if t.KeyPaths != nil {
		if allowed, err = t.KeyPaths(); err != nil {
			return r, err
		}
	}
	for _, f := range m.Files {
		if strings.HasPrefix(f.Name, keysDir) {
			if !filepath.IsAbs(f.Path) || !slices.Contains(allowed, filepath.Clean(f.Path)) {
				r.Keys = append(r.Keys, fmt.Sprintf("skipped %s: server.yml does not name that file", f.Path))
				continue
			}
			what, err := placeFile(filepath.Join(tmp, f.Name), filepath.Clean(f.Path), 0o600, filepath.Dir(t.DBPath))
			if err != nil {
				return r, err
			}
			r.Keys = append(r.Keys, what)
		}
	}
	return r, nil
}

// unpack extracts the archive into dir and checks it against its manifest.
func unpack(path, dir string) (Manifest, error) {
	f, err := os.Open(path) //nolint:gosec // the archive the user named
	if err != nil {
		return Manifest{}, errcode.Wrap(errcode.Backup, err, "open backup")
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return Manifest{}, errcode.Wrap(errcode.Backup, err, "%s is not a heroci backup", path)
	}
	tr := tar.NewReader(gz)

	var m Manifest
	got := map[string]File{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return m, errcode.Wrap(errcode.Backup, err, "read %s", path)
		}
		if h.Name == manifestName {
			if err := json.NewDecoder(io.LimitReader(tr, 1<<20)).Decode(&m); err != nil {
				return m, errcode.Wrap(errcode.Backup, err, "read the manifest of %s", path)
			}
			continue
		}
		if !allowedMember(h.Name) || h.Typeflag != tar.TypeReg {
			return m, errcode.New(errcode.Backup, "%s holds %q, which no heroci backup has", path, h.Name)
		}
		dest := filepath.Join(dir, filepath.FromSlash(h.Name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return m, err
		}
		if err := writeFile(dest, tr); err != nil {
			return m, err
		}
		size, sum, err := digest(dest)
		if err != nil {
			return m, err
		}
		got[h.Name] = File{Name: h.Name, Size: size, SHA256: sum}
	}
	return m, verify(m, got, path)
}

func allowedMember(name string) bool {
	if name == dbName || name == configName {
		return true
	}
	base, ok := strings.CutPrefix(name, keysDir)
	return ok && base != "" && base != "." && base != ".." && !strings.ContainsAny(base, `/\`)
}

func verify(m Manifest, got map[string]File, path string) error {
	if m.Format != Format {
		return errcode.New(errcode.Backup, "%s has backup format %d; this hero reads format %d", path, m.Format, Format)
	}
	if len(got) != len(m.Files) {
		return errcode.New(errcode.Backup, "%s holds %d files, its manifest lists %d: it is incomplete", path, len(got), len(m.Files))
	}
	for _, want := range m.Files {
		have, ok := got[want.Name]
		if !ok || have.SHA256 != want.SHA256 || have.Size != want.Size {
			return errcode.New(errcode.Backup, "%s in %s does not match its checksum: the backup is damaged", want.Name, path)
		}
	}
	if _, ok := got[dbName]; !ok {
		return errcode.New(errcode.Backup, "%s holds no database", path)
	}
	return nil
}

func writeFile(dest string, r io.Reader) error {
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // inside our own temporary directory
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	if syncErr := out.Sync(); err == nil {
		err = syncErr
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}

// replaceDB moves the current database (with its WAL files) aside, never
// deleting it, and puts the new one in its place.
func replaceDB(newDB, dbPath string) (old string, err error) {
	if _, err := os.Stat(dbPath); err == nil {
		old = dbPath + ".before-restore-" + time.Now().UTC().Format("20060102T150405Z")
		for _, suffix := range []string{"", "-wal", "-shm"} {
			err := os.Rename(dbPath+suffix, old+suffix)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return "", fmt.Errorf("move the current database aside: %w", err)
			}
		}
	}
	if err := os.Rename(newDB, dbPath); err != nil {
		return old, fmt.Errorf("put the restored database in place: %w", err)
	}
	matchOwner(dbPath, filepath.Dir(dbPath))
	return old, nil
}

// placeFile writes src to dest if dest does not exist. An existing,
// different dest is kept and the backup's copy is put next to it: the
// person restoring decides which one is right. A new file gets the owner
// of ownerOf (the data directory).
func placeFile(src, dest string, mode os.FileMode, ownerOf string) (string, error) {
	data, err := os.ReadFile(src) //nolint:gosec // inside our own temporary directory
	if err != nil {
		return "", err
	}
	current, err := os.ReadFile(dest) //nolint:gosec // a path from the backup's manifest or the user
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
			return "", err
		}
		if err := os.WriteFile(dest, data, mode); err != nil { //nolint:gosec // dest is the config path or a key path server.yml names
			return "", fmt.Errorf("restore %s: %w", dest, err)
		}
		matchOwner(dest, ownerOf) // hero serve must be able to read it
		return "restored " + dest, nil
	case err != nil:
		return "", fmt.Errorf("read %s: %w", dest, err)
	case bytes.Equal(current, data):
		return dest + " is already the same", nil
	}
	if err := os.WriteFile(dest+".from-backup", data, mode); err != nil { //nolint:gosec // as above
		return "", fmt.Errorf("write %s.from-backup: %w", dest, err)
	}
	return fmt.Sprintf("kept %s; the backup's copy, which differs, is %s.from-backup", dest, dest), nil
}

// ReadConfig returns the server.yml inside a backup, without checking
// the rest: restore reads it first to learn where the data goes.
func ReadConfig(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // the archive the user named
	if err != nil {
		return nil, errcode.Wrap(errcode.Backup, err, "open backup")
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, errcode.Wrap(errcode.Backup, err, "%s is not a heroci backup", path)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err != nil {
			return nil, errcode.New(errcode.Backup, "%s holds no server.yml", path)
		}
		if h.Name == configName {
			return io.ReadAll(io.LimitReader(tr, 1<<20))
		}
	}
}
