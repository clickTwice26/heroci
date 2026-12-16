package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/clickTwice26/heroci/internal/store"
)

// Format is the version of the archive layout.
const Format = 1

// Archive member names.
const (
	manifestName = "manifest.json"
	dbName       = "hero.db"
	configName   = "server.yml"
	keysDir      = "keys/"
)

// Manifest describes a backup. It is the first member of the archive.
type Manifest struct {
	Format      int       `json:"format"`
	HeroVersion string    `json:"hero_version"`
	Schema      int       `json:"schema"` // database schema version
	CreatedAt   time.Time `json:"created_at"`
	Files       []File    `json:"files"`
}

// File is one member of the archive.
type File struct {
	Name   string `json:"name"`           // in the archive
	Path   string `json:"path,omitempty"` // where it came from on the server (key files)
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Source is what to back up.
type Source struct {
	DBPath      string
	ConfigPath  string
	KeyFiles    []string // secrets key, webhook secrets, GitHub key: only if asked
	HeroVersion string
	TempDir     string // for the database snapshot; on the same disk as DBPath is fastest
}

// Create writes a backup of src to out.
func Create(ctx context.Context, src Source, out io.Writer) (Manifest, error) {
	tmp, err := os.MkdirTemp(src.TempDir, "hero-backup-")
	if err != nil {
		return Manifest{}, fmt.Errorf("temporary directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	snapshot := filepath.Join(tmp, dbName)
	schema, err := store.Snapshot(ctx, src.DBPath, snapshot)
	if err != nil {
		return Manifest{}, err
	}
	m := Manifest{Format: Format, HeroVersion: src.HeroVersion, Schema: schema, CreatedAt: time.Now().UTC()}
	members := []File{{Name: dbName, Path: snapshot}, {Name: configName, Path: src.ConfigPath}}
	for _, k := range src.KeyFiles {
		members = append(members, File{Name: keysDir + filepath.Base(k), Path: k})
	}
	for i := range members {
		if members[i].Size, members[i].SHA256, err = digest(members[i].Path); err != nil {
			return Manifest{}, err
		}
		recorded := members[i]
		if recorded.Name == dbName || recorded.Name == configName {
			recorded.Path = "" // restore puts these where the new server's config says
		}
		m.Files = append(m.Files, recorded)
	}

	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	manifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Manifest{}, err
	}
	if err := writeMember(tw, manifestName, 0o600, manifest); err != nil {
		return Manifest{}, err
	}
	for _, f := range members {
		if err := copyMember(tw, f); err != nil {
			return Manifest{}, err
		}
	}
	if err := tw.Close(); err != nil {
		return Manifest{}, fmt.Errorf("write backup: %w", err)
	}
	if err := gz.Close(); err != nil {
		return Manifest{}, fmt.Errorf("write backup: %w", err)
	}
	return m, nil
}

func digest(path string) (size int64, sum string, err error) {
	f, err := os.Open(path) //nolint:gosec // paths come from the server's own config
	if err != nil {
		return 0, "", fmt.Errorf("back up %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	size, err = io.Copy(h, f)
	if err != nil {
		return 0, "", fmt.Errorf("read %s: %w", path, err)
	}
	return size, hex.EncodeToString(h.Sum(nil)), nil
}

func writeMember(tw *tar.Writer, name string, mode int64, data []byte) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data)), ModTime: time.Now()}); err != nil {
		return fmt.Errorf("write backup: %w", err)
	}
	_, err := tw.Write(data)
	return err
}

// copyMember adds a file, checking it did not change size since it was
// digested: a backup must hold exactly what its manifest says.
func copyMember(tw *tar.Writer, f File) error {
	in, err := os.Open(f.Path)
	if err != nil {
		return fmt.Errorf("back up %s: %w", f.Path, err)
	}
	defer func() { _ = in.Close() }()
	if err := tw.WriteHeader(&tar.Header{Name: f.Name, Mode: 0o600, Size: f.Size, ModTime: time.Now()}); err != nil {
		return fmt.Errorf("write backup: %w", err)
	}
	if _, err := io.CopyN(tw, in, f.Size); err != nil {
		return fmt.Errorf("back up %s (did it change during the backup?): %w", f.Path, err)
	}
	return nil
}
