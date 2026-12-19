package runner

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/clickTwice26/heroci/internal/actions"
	"github.com/clickTwice26/heroci/internal/container"
	"github.com/clickTwice26/heroci/internal/pipeline"
)

// containerPath is PATH in a job's container, which $GITHUB_PATH adds
// folders before: the container's own PATH is not known here.
const containerPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// jobState is what a job's steps leave for its later steps: variables
// and PATH folders actions add, action steps' outputs, and the post
// steps to run at the end.
type jobState struct {
	mu      sync.Mutex
	env     map[string]string            // $GITHUB_ENV
	path    []string                     // $GITHUB_PATH, newest first
	steps   map[string]map[string]string // outputs of action steps with an id
	posts   []func(context.Context, bool) error
	actions *actions.Runner
}

func newJobState() *jobState {
	return &jobState{env: map[string]string{}, steps: map[string]map[string]string{}}
}

// apply adds the state to a step's environment.
func (s *jobState) apply(env map[string]string, inContainer bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.Copy(env, s.env)
	for id, outputs := range s.steps {
		for name, value := range outputs {
			env[pipeline.StepOutputEnv(id, name)] = value
		}
	}
	if len(s.path) > 0 {
		base := env["PATH"]
		if inContainer {
			base = containerPath
		}
		env["PATH"] = strings.Join(append(slices.Clone(s.path), base), string(os.PathListSeparator))
	}
}

// runAction runs a step that uses an action.
func runAction(ctx context.Context, job *pipeline.Job, step *pipeline.Step, opts Options) error {
	if opts.ActionsDir == "" {
		return errors.New("this machine has no folder for actions")
	}
	ctx, cancel := context.WithTimeout(ctx, step.Timeout)
	defer cancel()
	st := opts.state
	host := &actionHost{job: job, step: step, opts: opts}
	if st.actions == nil {
		st.actions = &actions.Runner{
			Cache: &actions.Cache{Dir: opts.ActionsDir},
			Job: actions.Job{
				Workspace: opts.Dir,
				Temp:      opts.outputs.dir,
				Github:    githubContext(job, opts),
				Inputs:    opts.Inputs,
				User:      currentUser(),
				Matrix:    job.Matrix,
				Needs:     job.NeedOutputs,
			},
		}
	}
	st.actions.Host = host // the step's own: its env and timeout
	res, err := st.actions.Run(ctx, actions.Step{ID: step.ID, Name: step.Name, Uses: step.Uses, With: step.With, Env: step.Env},
		actionEnv(job, step, opts), jobSecrets(job, opts))
	st.mu.Lock()
	defer st.mu.Unlock()
	st.posts = append(st.posts, res.Posts...)
	if step.ID != "" {
		st.steps[step.ID] = res.Outputs
	}
	return err
}

// runPosts runs the post steps of the job's actions, newest first.
func runPosts(ctx context.Context, job *pipeline.Job, opts Options, failed bool) error {
	st := opts.state
	var firstErr error
	for i := len(st.posts) - 1; i >= 0; i-- {
		if err := st.posts[i](ctx, failed); err != nil {
			opts.Log.Printf(job.ID, "✗ post: %v", err)
			firstErr = cmpErr(firstErr, err)
		}
	}
	return firstErr
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// actionEnv is the env context of an action step: what hero.yml and the
// job's earlier steps set, not the machine's environment.
func actionEnv(job *pipeline.Job, step *pipeline.Step, opts Options) map[string]string {
	env := heroEnv(job, opts)
	maps.Copy(env, job.Env)
	opts.state.apply(env, opts.containers.inContainer())
	delete(env, "PATH")
	maps.Copy(env, step.Env)
	return env
}

func jobSecrets(job *pipeline.Job, opts Options) map[string]string {
	out := map[string]string{}
	for _, name := range job.Secrets {
		out[name] = opts.Secrets[name]
	}
	return out
}

// githubContext is the github context of the job's actions. heroci's
// events are named as GitHub names them.
func githubContext(job *pipeline.Job, opts Options) map[string]any {
	event := map[string]string{
		pipeline.EventTag: "push", pipeline.EventManual: "workflow_dispatch", pipeline.EventAfter: "workflow_run",
	}[opts.Event]
	if event == "" {
		event = opts.Event
	}
	ref, tag := opts.Info.Branch, opts.Info.Tag != ""
	if tag {
		ref = opts.Info.Tag
	}
	token := ""
	if slices.Contains(job.Secrets, "GITHUB_TOKEN") {
		token = opts.Secrets["GITHUB_TOKEN"]
	}
	return actions.GithubContext(opts.Repo, opts.RunID, 1, event, opts.Info.SHA, ref, tag, job.Name, opts.Dir, token)
}

// actionHost runs an action step's processes for the actions package.
type actionHost struct {
	job  *pipeline.Job
	step *pipeline.Step
	opts Options
}

// Run runs a process with the step's environment, less the job's
// secrets: an action gets those only through with: or env:.
func (h *actionHost) Run(ctx context.Context, p actions.Process) error {
	env := map[string]string{}
	for _, kv := range stepEnv(h.job, h.step, h.opts) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	for _, name := range h.job.Secrets {
		delete(env, name)
	}
	maps.Copy(env, p.Env)
	list := make([]string, 0, len(env))
	for _, k := range slices.Sorted(maps.Keys(env)) {
		list = append(list, k+"="+env[k])
	}
	c := Command{Args: p.Argv, Dir: p.Dir, Env: list, Timeout: h.step.Timeout, Grace: h.opts.Grace, Output: p.Output}
	if p.OnHost {
		c.Env = append(c.Env, container.ClientEnv(os.Environ())...)
	} else if c.Args, c.Env = h.opts.containers.execCommand(h.opts, p.Dir, list, p.Argv); c.Args == nil {
		c.Args = p.Argv
	}
	err := Exec(ctx, c)
	if f, ok := p.Output.(interface{ Flush() error }); ok {
		err = errors.Join(err, f.Flush())
	}
	return err
}

func (h *actionHost) Printf(format string, args ...any) { h.opts.Log.Printf(h.job.ID, format, args...) }

func (h *actionHost) Output() io.Writer { return flushOnWrite{h.opts.Log.Writer(h.job.ID)} }

func (h *actionHost) Mask(value string) { h.opts.Log.AddMask(value) }

func (h *actionHost) SetEnv(name, value string) {
	h.opts.state.mu.Lock()
	defer h.opts.state.mu.Unlock()
	h.opts.state.env[name] = value
}

func (h *actionHost) AddPath(dir string) {
	h.opts.state.mu.Lock()
	defer h.opts.state.mu.Unlock()
	h.opts.state.path = append([]string{dir}, h.opts.state.path...)
}

func (h *actionHost) Engine() (*container.Engine, error) {
	if h.opts.Engine != nil {
		return h.opts.Engine, nil
	}
	return container.Detect(lookup(h.opts.Env), "hero")
}

// flushOnWrite writes a last line without a newline when the process
// ends: actions.commandWriter writes whole lines, so it rarely matters.
type flushOnWrite struct{ w *LineWriter }

func (f flushOnWrite) Write(p []byte) (int, error) { return f.w.Write(p) }

func (f flushOnWrite) Flush() error {
	f.w.Flush()
	return nil
}
