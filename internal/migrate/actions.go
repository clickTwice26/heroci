package migrate

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/glob"
)

// action converts a uses: step. A few actions are so common, and have
// such a direct heroci equivalent, that they are converted; any other
// becomes a step that fails until a person replaces it.
func (c *converter) action(where string, job *config.Job, s *Step) {
	name, _, _ := strings.Cut(strings.ToLower(s.Uses), "@")
	switch {
	case name == "actions/checkout":
		c.checkout(where, s)
	case setupImages[name].image != "":
		c.setup(where, name, job, s)
	case name == "actions/cache" || name == "actions/cache/restore":
		c.cache(where, job, s)
	case name == "actions/upload-artifact":
		c.artifact(where, job, s)
	case name == "actions/download-artifact":
		c.unconverted(where, job, s, "heroci keeps artifacts per job and does not hand them to other jobs yet", docOutputs)
	case strings.HasPrefix(name, "./"):
		c.unconverted(where, job, s, "copy the steps of this local action into the job", docActions)
	default:
		c.unconverted(where, job, s, "replace it with the commands it runs; support for marketplace actions is planned", docActions)
	}
}

// unconverted stands a failing step in for the action.
func (c *converter) unconverted(where string, job *config.Job, s *Step, why, doc string) {
	c.add(Manual, where, "action "+s.Uses+" not converted", why, doc)
	job.Steps = append(job.Steps, placeholder("replace the action "+s.Uses+" with commands"))
}

// checkout is dropped: heroci checks out the commit before every job.
func (c *converter) checkout(where string, s *Step) {
	c.add(Mapped, where, "actions/checkout removed", "heroci checks out the commit before every job", docActions)
	for _, key := range slices.Sorted(maps.Keys(s.With)) {
		c.add(Manual, where+" with."+key, "not converted", "heroci's checkout has no settings; run git commands in a step if you need this", docActions)
	}
}

// setupImages are the setup actions that become a container image, and
// the input that holds the version.
var setupImages = map[string]struct{ image, input string }{
	"actions/setup-go":     {"golang", "go-version"},
	"actions/setup-node":   {"node", "node-version"},
	"actions/setup-python": {"python", "python-version"},
	"actions/setup-java":   {"eclipse-temurin", "java-version"},
	"actions/setup-dotnet": {"mcr.microsoft.com/dotnet/sdk", "dotnet-version"},
	"ruby/setup-ruby":      {"ruby", "ruby-version"},
}

var imageTag = regexp.MustCompile(`^[A-Za-z0-9_.${}-]+$`)

// setup turns a setup-* action into the job's container image, the
// heroci way to pin a toolchain version.
func (c *converter) setup(where, name string, job *config.Job, s *Step) {
	setup := setupImages[name]
	version, _, unknown := shellVars(strings.TrimSpace(s.With[setup.input]))
	version = strings.TrimSuffix(strings.TrimSuffix(version, ".x"), "/*")
	if version == "stable" {
		version = "latest"
	}
	switch {
	case job.Container != nil:
		c.add(Manual, where, name+" not converted", "the job already runs in "+job.Container.Image+"; install the tool there", docActions)
	case len(unknown) > 0 || !imageTag.MatchString(version):
		c.add(Manual, where, name+" not converted", "without a plain "+setup.input+" there is no image to pick; set container: yourself", docActions)
	default:
		job.Container = &config.Container{Image: setup.image + ":" + version}
		c.add(Mapped, where, name+" became container: "+job.Container.Image,
			containerWhy+". To use the tools installed on the server instead, remove container:", docActions)
	}
	for _, key := range slices.Sorted(maps.Keys(s.With)) {
		if key != setup.input {
			c.add(Mapped, where+" with."+key, "not kept", "the image decides how the tool is set up; use cache: for caches", docActions)
		}
	}
}

// hashFiles finds the patterns of hashFiles('a', 'b') in a cache key.
var hashFiles = regexp.MustCompile(`hashFiles\(([^)]*)\)`)

// cache turns actions/cache into a job cache: heroci restores it when
// the files of the key are unchanged, as hashFiles does on GitHub.
func (c *converter) cache(where string, job *config.Job, s *Step) {
	var key []string
	for _, m := range hashFiles.FindAllStringSubmatch(s.With["key"], -1) {
		for _, p := range strings.Split(m[1], ",") {
			if p = strings.Trim(strings.TrimSpace(p), `'"`); glob.Valid(p) == nil {
				key = append(key, p)
			}
		}
	}
	paths := c.paths(where+" with.path", s.With["path"], "your home directory already persists on the server")
	if len(key) == 0 || len(paths) == 0 {
		c.add(Manual, where, "actions/cache not converted", "heroci caches need key files (hashFiles) and paths in the repository", docActions)
		return
	}
	job.Cache = append(job.Cache, &config.Cache{Key: key, Paths: paths})
	c.add(Mapped, where, "actions/cache became cache:", "heroci keys a cache by its files' content and keeps it on the server", docActions)
	if s.With["restore-keys"] != "" {
		c.add(Mapped, where+" with.restore-keys", "not kept", "heroci restores a cache only when its key files are unchanged", docActions)
	}
}

// artifact turns actions/upload-artifact into the job's artifacts.
func (c *converter) artifact(where string, job *config.Job, s *Step) {
	paths := c.paths(where+" with.path", s.With["path"], "list files in the repository")
	when, ok := artifactWhen(s.If)
	if len(paths) == 0 || !ok {
		c.add(Manual, where, "actions/upload-artifact not converted", "heroci artifacts are paths in the repository, kept on success, failure or always", docOutputs)
		return
	}
	if job.Artifacts == nil {
		job.Artifacts = &config.Artifacts{When: when}
	}
	job.Artifacts.Paths = appendNew(job.Artifacts.Paths, paths...)
	if days, err := strconv.Atoi(s.With["retention-days"]); err == nil && days > 0 {
		job.Artifacts.Retention = config.Duration(time.Duration(days) * 24 * time.Hour)
	}
	c.add(Mapped, where, "actions/upload-artifact became artifacts:", "heroci keeps one set of artifacts per job; download them with `hero artifacts`", docOutputs)
}

// artifactWhen maps the step's if: to artifacts.when.
func artifactWhen(cond string) (string, bool) {
	cond = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(cond), "${{"), "}}"))
	switch cond {
	case "", "success()":
		return "", true
	case "always()", "!cancelled()":
		return "always", true
	case "failure()":
		return "failure", true
	}
	return "", false
}

// paths reads a newline-separated path input. heroci paths are files or
// folders in the repository, so others are reported; home says what to
// tell about paths in the home directory.
func (c *converter) paths(where, value, home string) []string {
	var out []string
	for _, p := range strings.Split(value, "\n") {
		p = strings.TrimSpace(p)
		switch {
		case p == "":
		case strings.HasPrefix(p, "~") || strings.HasPrefix(p, "$HOME"):
			c.add(Mapped, where, p+" not kept", home, docActions)
		case strings.HasPrefix(p, "/") || strings.HasPrefix(p, "!") || strings.ContainsAny(p, "*?[$") || glob.Valid(p) != nil:
			c.add(Manual, where, p+" not kept", fmt.Sprintf("heroci paths are files or folders in the repository, without patterns; %s", home), docActions)
		default:
			out = append(out, strings.TrimPrefix(p, "./"))
		}
	}
	return out
}
