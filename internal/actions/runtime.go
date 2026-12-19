package actions

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/container"
)

// maxDepth bounds composite actions that use other actions, as GitHub
// does, so an action that uses itself fails instead of running forever.
const maxDepth = 9

// Host is what the runner gives the actions of a job.
type Host interface {
	// Run runs a process of the step, in the job's container when it has
	// one, unless p.OnHost. Its environment is the step's own (without
	// the job's secrets) and the job's $GITHUB_ENV and $GITHUB_PATH
	// changes, plus p.Env.
	Run(ctx context.Context, p Process) error
	// Printf writes a status line to the job's log.
	Printf(format string, args ...any)
	// Output returns a writer to the job's log for one process.
	Output() io.Writer
	// Mask hides value in the log from now on.
	Mask(value string)
	// SetEnv and AddPath change the environment of the job's later steps.
	SetEnv(name, value string)
	AddPath(dir string)
	// Engine is the container engine, for Docker actions.
	Engine() (*container.Engine, error)
}

// Process is one process an action runs.
type Process struct {
	Argv   []string
	Dir    string
	Env    map[string]string
	Output io.Writer
	OnHost bool // a docker command, run beside the job's container
}

// Job is what the actions of one job know about it.
type Job struct {
	Workspace string // the checkout, an absolute path
	// Temp is a folder of the job's, visible in its container, for the
	// files actions write commands to and for $RUNNER_TEMP.
	Temp   string
	Github map[string]any    // the github context; see GithubContext
	Inputs map[string]string // the run's inputs
	User   string            // "uid:gid" Docker actions run as; "": the image's user
	Matrix map[string]string // the job's matrix values
	// Needs are the outputs of the jobs this one needs, by job.
	Needs map[string]map[string]string
}

// Runner runs the action steps of one job, in order.
type Runner struct {
	Cache *Cache
	Host  Host
	Job   Job

	steps map[string]any // the steps context: outputs of steps with an id
	n     int            // file-command folders made
}

// Step is a step that uses an action. With and Env may hold ${{ }}.
type Step struct {
	ID, Name, Uses string
	With, Env      map[string]string
}

// Result is what an action step leaves.
type Result struct {
	Outputs map[string]string
	// Posts run at the end of the job, after its other steps, in the
	// reverse order of the steps. failed says whether the job failed.
	Posts []func(ctx context.Context, failed bool) error
}

// Run runs step. env is the step's environment as hero.yml sets it and
// secrets the job's: actions get secrets only through ${{ secrets.X }}.
func (r *Runner) Run(ctx context.Context, step Step, env, secrets map[string]string) (Result, error) {
	if r.steps == nil {
		r.steps = map[string]any{}
	}
	if err := checkSecrets(step, secrets); err != nil {
		return Result{}, err
	}
	ctxs := r.contexts(env, nil, r.steps)
	ctxs["secrets"] = toAny(secrets)
	res, err := r.invoke(ctx, 0, step, ctxs)
	if step.ID != "" {
		r.steps[step.ID] = stepContext(res.Outputs, err)
	}
	return res, err
}

// secretRef finds secrets.NAME and secrets['NAME'] in ${{ }}.
var secretRef = regexp.MustCompile(`secrets(?:\.([A-Za-z_][A-Za-z0-9_]*)|\[\s*'([^']*)'\s*\])`)

// checkSecrets fails a step that uses a secret its job does not list in
// secrets:, which would otherwise be an empty string.
func checkSecrets(step Step, secrets map[string]string) error {
	for _, m := range []map[string]string{step.With, step.Env} {
		for _, v := range m {
			for _, ref := range secretRef.FindAllStringSubmatch(v, -1) {
				name := ref[1] + ref[2]
				if _, ok := secrets[name]; !ok {
					return fmt.Errorf("the step uses secret %s, which is not in its job's `secrets:` list", name)
				}
			}
		}
	}
	return nil
}

// contexts are the values ${{ }} reads in a step.
func (r *Runner) contexts(env, inputs map[string]string, steps map[string]any) Contexts {
	if inputs == nil {
		inputs = r.Job.Inputs
	}
	return Contexts{
		"github": r.Job.Github,
		"runner": r.runnerContext(),
		"env":    toAny(env),
		"inputs": toAny(inputs),
		"steps":  steps,
		"job":    map[string]any{"status": "success"},
		"matrix": toAny(r.Job.Matrix),
		"needs":  r.needsContext(),
	}
}

// needsContext is needs.<job>.outputs.<name>; a needed job succeeded,
// or this one would not run.
func (r *Runner) needsContext() map[string]any {
	out := map[string]any{}
	for job, outputs := range r.Job.Needs {
		out[job] = map[string]any{"outputs": toAny(outputs), "result": "success"}
	}
	return out
}

func (r *Runner) runnerContext() map[string]any {
	return map[string]any{
		"os":          runnerOS(),
		"arch":        runnerArch(),
		"name":        "hero",
		"temp":        filepath.Join(r.Job.Temp, "tmp"),
		"tool_cache":  r.toolCache(),
		"environment": "self-hosted",
	}
}

// toolCache is shared by the machine's jobs, as on a self-hosted GitHub
// runner, so setup actions download a tool once. "_tool" is not a
// GitHub account name, so it cannot be an action's folder.
func (r *Runner) toolCache() string {
	return filepath.Join(r.Cache.Dir, "_tool")
}

// invoke runs one action step: in hero.yml, or in a composite action.
func (r *Runner) invoke(ctx context.Context, depth int, step Step, ctxs Contexts) (Result, error) {
	if depth > maxDepth {
		return Result{}, fmt.Errorf("%s: actions use other actions more than %d levels deep", step.Uses, maxDepth)
	}
	with, err := interpolateMap(step.With, ctxs)
	if err != nil {
		return Result{}, fmt.Errorf("with: %w", err)
	}
	env, err := interpolateMap(step.Env, ctxs)
	if err != nil {
		return Result{}, fmt.Errorf("env: %w", err)
	}
	ref, err := ParseRef(step.Uses)
	if err != nil {
		return Result{}, err
	}
	a, err := r.load(ctx, ref)
	if err != nil {
		return Result{}, err
	}
	inv := &invocation{r: r, ref: ref, action: a, depth: depth, stepID: cmp.Or(step.ID, step.Name), env: env, ctxs: ctxs}
	if inv.inputs, err = r.inputs(a, with, ctxs); err != nil {
		return Result{}, err
	}
	kind, err := a.Kind()
	if err != nil {
		return Result{}, err
	}
	switch kind {
	case Composite:
		return inv.composite(ctx)
	case Node:
		return inv.node(ctx)
	default:
		return inv.docker(ctx)
	}
}

// load finds the action ref names, fetching it if needed.
func (r *Runner) load(ctx context.Context, ref Ref) (*Action, error) {
	switch {
	case ref.Image != "":
		return &Action{Name: ref.String(), Runs: Runs{Using: "docker", Image: ref.String()}}, nil
	case ref.Local != "":
		return Load(filepath.Join(r.Job.Workspace, ref.Local))
	}
	dir, sha, err := r.Cache.Fetch(ctx, ref)
	if err != nil {
		return nil, err
	}
	r.Host.Printf("  %s is commit %s", ref, sha)
	return Load(filepath.Join(dir, ref.Path))
}

// inputs gives each input its with: value, or its default.
func (r *Runner) inputs(a *Action, with map[string]string, ctxs Contexts) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(with)) {
		if _, ok := a.Inputs[name]; !ok && a.Inputs != nil {
			r.Host.Printf("  ! %s takes no input %q", cmp.Or(a.Name, "the action"), name)
		}
		out[name] = with[name]
	}
	for name, in := range a.Inputs {
		if _, ok := out[name]; ok || in == nil {
			continue
		}
		v, err := Interpolate(in.Default, ctxs, nil)
		if err != nil {
			return nil, fmt.Errorf("input %s: default: %w", name, err)
		}
		out[name] = v
		if v == "" && in.Required == "true" {
			r.Host.Printf("  ! input %q is required and not set", name)
		}
	}
	return out, nil
}

// invocation is one action running.
type invocation struct {
	r      *Runner
	ref    Ref
	action *Action
	depth  int
	stepID string
	inputs map[string]string
	env    map[string]string // the step's env:
	ctxs   Contexts          // the contexts of the step that uses the action
}

// files are the file commands of one step: $GITHUB_OUTPUT and the rest.
type files struct {
	dir                                   string
	output, env, path, state, summary, ev string
}

// newFiles makes the files of one step. The folder is writable by
// anyone, as the job's container may run as another user than heroci;
// its name is random.
func (r *Runner) newFiles() (*files, error) {
	r.n++
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	dir := filepath.Join(r.Job.Temp, fmt.Sprintf("step-%d-%s", r.n, hex.EncodeToString(b)))
	if err := os.MkdirAll(filepath.Join(r.Job.Temp, "tmp"), 0o777); err != nil { //nolint:gosec // see above
		return nil, err
	}
	if err := os.Mkdir(dir, 0o777); err != nil { //nolint:gosec // see above
		return nil, err
	}
	if err := os.Chmod(dir, 0o777); err != nil { //nolint:gosec // see above; Mkdir obeys the umask
		return nil, err
	}
	f := &files{dir: dir}
	for name, p := range map[string]*string{"output": &f.output, "env": &f.env, "path": &f.path,
		"state": &f.state, "summary": &f.summary, "event.json": &f.ev} {
		*p = filepath.Join(dir, name)
		content := ""
		if name == "event.json" {
			content = "{}"
		}
		if err := os.WriteFile(*p, []byte(content), 0o666); err != nil { //nolint:gosec // see newFiles
			return nil, err
		}
	}
	return f, nil
}

// envName is a valid name for $GITHUB_ENV.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// finish reads what the step wrote to its files: its outputs, and the
// job's new variables and PATH folders, which go to the host.
func (f *files) finish(h Host, w *commandWriter) (outputs, state map[string]string, err error) {
	if err := w.Flush(); err != nil {
		return nil, nil, err
	}
	read := func(path, label string, valid func(string) bool) (map[string]string, error) {
		data, err := readLimited(path)
		if err != nil {
			return nil, err
		}
		return ParseFile(label, data, valid)
	}
	anyName := func(name string) bool { return name != "" }
	if outputs, err = read(f.output, "$GITHUB_OUTPUT", anyName); err != nil {
		return nil, nil, err
	}
	if state, err = read(f.state, "$GITHUB_STATE", anyName); err != nil {
		return nil, nil, err
	}
	env, err := read(f.env, "$GITHUB_ENV", envName.MatchString)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		h.SetEnv(name, env[name])
	}
	paths, err := readLimited(f.path)
	if err != nil {
		return nil, nil, err
	}
	for line := range strings.Lines(string(paths)) {
		if dir := strings.TrimSpace(line); dir != "" {
			h.AddPath(dir)
		}
	}
	maps.Copy(w.outputs, outputs) // the file wins over ::set-output::
	maps.Copy(w.state, state)
	return w.outputs, w.state, nil
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // a file of the job's
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileCommand+1))
	if err == nil && len(data) > MaxFileCommand {
		err = fmt.Errorf("%s is larger than %d bytes", filepath.Base(path), MaxFileCommand)
	}
	return data, err
}

// processEnv is GitHub's environment for a process of the action, as
// seen from the job's container (or the host). The Docker runner maps
// the paths into its own container.
func (inv *invocation) processEnv(f *files, extra map[string]string) map[string]string {
	r := inv.r
	g := r.Job.Github
	env := map[string]string{
		"CI":                       "true",
		"GITHUB_ACTIONS":           "true",
		"GITHUB_WORKSPACE":         r.Job.Workspace,
		"GITHUB_OUTPUT":            f.output,
		"GITHUB_ENV":               f.env,
		"GITHUB_PATH":              f.path,
		"GITHUB_STATE":             f.state,
		"GITHUB_STEP_SUMMARY":      f.summary,
		"GITHUB_EVENT_PATH":        f.ev,
		"GITHUB_ACTION":            inv.stepID,
		"GITHUB_ACTION_PATH":       inv.action.Dir,
		"GITHUB_ACTION_REPOSITORY": strings.TrimPrefix(inv.ref.Owner+"/"+inv.ref.Repo, "/"),
		"GITHUB_ACTION_REF":        inv.ref.Version,
		"RUNNER_OS":                runnerOS(),
		"RUNNER_ARCH":              runnerArch(),
		"RUNNER_NAME":              "hero",
		"RUNNER_ENVIRONMENT":       "self-hosted",
		"RUNNER_TEMP":              filepath.Join(r.Job.Temp, "tmp"),
		"RUNNER_TOOL_CACHE":        r.toolCache(),
	}
	for key, name := range map[string]string{
		"sha": "GITHUB_SHA", "ref": "GITHUB_REF", "ref_name": "GITHUB_REF_NAME", "ref_type": "GITHUB_REF_TYPE",
		"event_name": "GITHUB_EVENT_NAME", "repository": "GITHUB_REPOSITORY", "repository_owner": "GITHUB_REPOSITORY_OWNER",
		"server_url": "GITHUB_SERVER_URL", "api_url": "GITHUB_API_URL", "graphql_url": "GITHUB_GRAPHQL_URL",
		"run_id": "GITHUB_RUN_ID", "run_number": "GITHUB_RUN_NUMBER", "run_attempt": "GITHUB_RUN_ATTEMPT",
		"job": "GITHUB_JOB", "actor": "GITHUB_ACTOR",
	} {
		env[name] = text(g[key])
	}
	maps.Copy(env, inv.env)
	maps.Copy(env, extra)
	return env
}

// GithubContext is the github context of a run, from what heroci knows.
// ref is a branch, or a tag when tag is true.
func GithubContext(repo string, runID int64, attempt int, event, sha, ref string, tag bool, job, workspace, token string) map[string]any {
	full, kind := "refs/heads/"+ref, "branch"
	if tag {
		full, kind = "refs/tags/"+ref, "tag"
	}
	if ref == "" {
		full, kind = "", ""
	}
	owner, _, _ := strings.Cut(repo, "/")
	return map[string]any{
		"repository": repo, "repository_owner": owner,
		"sha": sha, "ref": full, "ref_name": ref, "ref_type": kind,
		"event_name": event, "event": map[string]any{},
		"run_id": fmt.Sprint(runID), "run_number": fmt.Sprint(runID), "run_attempt": fmt.Sprint(max(attempt, 1)),
		"job": job, "actor": "hero", "workspace": workspace, "token": token,
		"server_url": "https://github.com", "api_url": "https://api.github.com", "graphql_url": "https://api.github.com/graphql",
	}
}

func runnerOS() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	}
	return "Linux"
}

func runnerArch() string {
	switch runtime.GOARCH {
	case "arm64":
		return "ARM64"
	case "arm":
		return "ARM"
	case "386":
		return "X86"
	}
	return "X64"
}

func interpolateMap(m map[string]string, ctxs Contexts) (map[string]string, error) {
	out := make(map[string]string, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		v, err := Interpolate(m[k], ctxs, nil)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		out[k] = v
	}
	return out, nil
}

func toAny(m map[string]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// stepContext is steps.<id> after a step.
func stepContext(outputs map[string]string, err error) map[string]any {
	result := "success"
	if err != nil {
		result = "failure"
	}
	return map[string]any{"outputs": toAny(outputs), "outcome": result, "conclusion": result}
}
