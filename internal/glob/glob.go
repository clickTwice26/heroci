package glob

import (
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Valid reports whether pattern can be used: relative, with no ".."
// segment and every segment a valid path.Match pattern.
func Valid(pattern string) error {
	if pattern == "" {
		return fmt.Errorf("empty pattern")
	}
	if path.IsAbs(pattern) || filepath.IsAbs(pattern) {
		return fmt.Errorf("%q must be relative to the repository", pattern)
	}
	for _, seg := range strings.Split(pattern, "/") {
		if seg == ".." {
			return fmt.Errorf("%q may not use a .. segment", pattern)
		}
		if _, err := path.Match(seg, ""); err != nil {
			return fmt.Errorf("%q: bad pattern segment %q", pattern, seg)
		}
	}
	return nil
}

// Match reports whether name matches pattern. Both use "/".
func Match(pattern, name string) bool {
	return match(split(pattern), split(name))
}

func split(p string) []string {
	p = strings.Trim(path.Clean("/"+p), "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

func match(pattern, name []string) bool {
	for len(pattern) > 0 {
		if pattern[0] == "**" {
			rest := pattern[1:]
			for i := 0; i <= len(name); i++ { // "**" eats i segments
				if match(rest, name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		if ok, err := path.Match(pattern[0], name[0]); err != nil || !ok {
			return false
		}
		pattern, name = pattern[1:], name[1:]
	}
	return len(name) == 0
}

// Files lists the regular files under root that match any of patterns,
// as sorted slash paths relative to root. The .git directory is never
// searched. Symbolic links are listed but not followed.
func Files(root string, patterns []string) ([]string, error) {
	var found []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() || d.Type()&fs.ModeSymlink != 0 {
			if slices.ContainsFunc(patterns, func(pat string) bool { return Match(pat, rel) }) {
				found = append(found, rel)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", root, err)
	}
	return found, nil // WalkDir visits in lexical order
}
