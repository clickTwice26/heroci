package actions

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// Ref is what a step's `uses:` names.
type Ref struct {
	Owner, Repo string // a GitHub repository; empty for local and docker refs
	Path        string // the action's folder in the repository, "" for its root
	Version     string // a tag, branch or commit SHA
	Local       string // ./path: an action in the repository being built
	Image       string // docker://image: a container image run as the action
}

var (
	ghName    = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	versionRe = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
)

// ParseRef reads `owner/repo[/path]@version`, `./path` or `docker://image`.
func ParseRef(uses string) (Ref, error) {
	switch {
	case strings.HasPrefix(uses, "docker://"):
		image := strings.TrimPrefix(uses, "docker://")
		if image == "" || strings.ContainsAny(image, " \t") || strings.HasPrefix(image, "-") {
			return Ref{}, fmt.Errorf("uses %q: docker:// needs an image", uses)
		}
		return Ref{Image: image}, nil
	case strings.HasPrefix(uses, "./"):
		p := path.Clean(uses)
		if p == "." || strings.HasPrefix(p, "../") || p == ".." {
			return Ref{}, fmt.Errorf("uses %q: a local action is a folder in the repository", uses)
		}
		return Ref{Local: p}, nil
	}
	name, version, ok := strings.Cut(uses, "@")
	parts := strings.Split(name, "/")
	if !ok || len(parts) < 2 || !versionRe.MatchString(version) || strings.HasPrefix(version, "-") || strings.Contains(version, "..") {
		return Ref{}, fmt.Errorf("uses %q: write owner/repo@version, ./path or docker://image", uses)
	}
	for _, p := range parts {
		if !ghName.MatchString(p) || p == "." || p == ".." {
			return Ref{}, fmt.Errorf("uses %q: %q is not a valid name", uses, p)
		}
	}
	return Ref{Owner: parts[0], Repo: parts[1], Path: strings.Join(parts[2:], "/"), Version: version}, nil
}

// String is the ref as written in `uses:`.
func (r Ref) String() string {
	switch {
	case r.Image != "":
		return "docker://" + r.Image
	case r.Local != "":
		return "./" + r.Local
	}
	name := r.Owner + "/" + r.Repo
	if r.Path != "" {
		name += "/" + r.Path
	}
	return name + "@" + r.Version
}
