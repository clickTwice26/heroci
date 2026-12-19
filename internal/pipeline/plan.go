package pipeline

import (
	"cmp"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/errcode"
)

// Default timeouts, used when hero.yml does not set one. Nothing in heroci
// may run without a time limit.
const (
	DefaultJobTimeout  = 60 * time.Minute
	DefaultStepTimeout = 15 * time.Minute
)

// Plan is the list of jobs to run, ordered so every job comes after the
// jobs it needs.
type Plan struct {
	Jobs []*Job `json:"jobs"`
}

// Job is one runnable job: a config job with one matrix combination applied.
type Job struct {
	ID           string            `json:"id"`   // unique, e.g. "test[go=1.26]"
	Name         string            `json:"name"` // the key in hero.yml, e.g. "test"
	Matrix       Combination       `json:"matrix,omitempty"`
	Needs        []string          `json:"needs,omitempty"` // IDs of jobs that must finish first
	If           string            `json:"if,omitempty"`
	Env          map[string]string `json:"env,omitempty"` // pipeline env + job env + matrix env
	Timeout      time.Duration     `json:"timeout"`
	AllowFailure bool              `json:"allow_failure,omitempty"`
	WorkingDir   string            `json:"working_dir,omitempty"`
	Secrets      []string          `json:"secrets,omitempty"` // names; values come from the runner
	Cache        []Cache           `json:"cache,omitempty"`   // pipeline cache, then the job's
	Artifacts    *Artifacts        `json:"artifacts,omitempty"`
	RunsOn       []string          `json:"runs_on,omitempty"`   // labels the machine must have
	Container    string            `json:"container,omitempty"` // image the steps run in; "": on the host
	Services     []Service         `json:"services,omitempty"`  // by name
	Stage        int               `json:"stage"`               // 0 for jobs that need nothing; for display only
	IDToken      bool              `json:"id_token,omitempty"`  // may ask for OIDC ID tokens
	// NeedOutputs are the outputs of the jobs this one needs, by job
	// name, filled in by the runner when the job starts.
	NeedOutputs map[string]map[string]string `json:"need_outputs,omitempty"`
	Steps       []Step                       `json:"steps"`
}

// Cache is a set of paths kept between runs; see config.Cache.
type Cache struct {
	Key   []string `json:"key"`
	Paths []string `json:"paths"`
}

// DefaultArtifactRetention is how long artifacts are kept by default.
const DefaultArtifactRetention = 30 * 24 * time.Hour

// Artifacts are files kept after a job; see config.Artifacts.
type Artifacts struct {
	Paths     []string      `json:"paths"`
	When      string        `json:"when"` // "success", "failure" or "always"
	Retention time.Duration `json:"retention"`
}

// Service is a container started for a job; see config.Service.
type Service struct {
	Name   string            `json:"name"`
	Image  string            `json:"image"`
	Env    map[string]string `json:"env,omitempty"`
	Ports  []int             `json:"ports,omitempty"`
	Health string            `json:"health,omitempty"`
}

// Step is one shell command of a job.
type Step struct {
	Name         string            `json:"name"`
	ID           string            `json:"id,omitempty"`
	Run          string            `json:"run"`
	Uses         string            `json:"uses,omitempty"` // an action; see config.Step
	With         map[string]string `json:"with,omitempty"`
	If           string            `json:"if,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Timeout      time.Duration     `json:"timeout"`
	AllowFailure bool              `json:"allow_failure,omitempty"`
	WorkingDir   string            `json:"working_dir,omitempty"`
	Inputs       []string          `json:"inputs,omitempty"` // file patterns; see config.Step
}

// Build makes a plan from a validated file. If only is not empty, the plan
// holds just those jobs and everything they need.
func Build(f *config.File, only []string) (*Plan, error) {
	names, err := selectJobs(f, only)
	if err != nil {
		return nil, err
	}

	expanded := map[string][]*Job{} // job name → its matrix variants
	for _, name := range names {
		expanded[name] = expandJob(f, name)
		if len(expanded[name]) == 0 {
			return nil, errcode.New(errcode.ConfigInvalid, "jobs.%s.matrix: exclude leaves no combination to run", name)
		}
	}

	plan := &Plan{}
	for _, name := range orderByNeeds(f, names) {
		for _, job := range expanded[name] {
			for _, need := range f.Jobs[name].Needs {
				for _, dep := range expanded[need] {
					job.Needs = append(job.Needs, dep.ID)
					job.Stage = max(job.Stage, dep.Stage+1)
				}
			}
			plan.Jobs = append(plan.Jobs, job)
		}
	}
	return plan, nil
}

// selectJobs returns the requested job names plus everything they need.
func selectJobs(f *config.File, only []string) ([]string, error) {
	if len(only) == 0 {
		return config.JobNames(f), nil
	}
	selected := map[string]bool{}
	var add func(name string)
	add = func(name string) {
		if selected[name] {
			return
		}
		selected[name] = true
		for _, need := range f.Jobs[name].Needs {
			add(need)
		}
	}
	for _, name := range only {
		if f.Jobs[name] == nil {
			return nil, errcode.New(errcode.UnknownJob, "unknown job %q (jobs: %v)", name, config.JobNames(f))
		}
		add(name)
	}
	return slices.Sorted(maps.Keys(selected)), nil
}

// orderByNeeds sorts names so every job comes after the jobs it needs.
// Validation guarantees there are no cycles. Ties keep alphabetical order.
func orderByNeeds(f *config.File, names []string) []string {
	placed := map[string]bool{}
	var ordered []string
	for len(ordered) < len(names) {
		for _, name := range names {
			if placed[name] || !allPlaced(f.Jobs[name].Needs, placed) {
				continue
			}
			placed[name] = true
			ordered = append(ordered, name)
		}
	}
	return ordered
}

func allPlaced(needs []string, placed map[string]bool) bool {
	for _, need := range needs {
		if !placed[need] {
			return false
		}
	}
	return true
}

// expandJob makes one Job per matrix combination of the named config job.
func expandJob(f *config.File, name string) []*Job {
	cj := f.Jobs[name]
	var jobs []*Job
	for _, combo := range Expand(cj.Matrix) {
		job := &Job{
			ID:           name,
			Name:         name,
			Matrix:       combo,
			If:           cj.If,
			Env:          mergeEnv(f.Env, cj.Env),
			Timeout:      orDefault(cj.Timeout, DefaultJobTimeout),
			AllowFailure: cj.AllowFailure,
			IDToken:      cj.IDToken,
			WorkingDir:   cj.WorkingDir,
			Secrets:      slices.Clone(cj.Secrets),
			RunsOn:       slices.Clone(cj.RunsOn),
		}
		if len(combo) > 0 {
			job.ID = name + "[" + combo.Label() + "]"
			for key, value := range combo {
				job.Env[EnvName(key)] = value
			}
		}
		if a := cj.Artifacts; a != nil {
			job.Artifacts = &Artifacts{
				Paths:     slices.Clone(a.Paths),
				When:      cmp.Or(a.When, "success"),
				Retention: orDefault(a.Retention, DefaultArtifactRetention),
			}
		}
		addContainers(job, cj)
		for _, c := range slices.Concat(f.Cache, cj.Cache) {
			job.Cache = append(job.Cache, Cache{Key: slices.Clone(c.Key), Paths: slices.Clone(c.Paths)})
		}
		for _, cs := range cj.Steps {
			job.Steps = append(job.Steps, buildStep(cs))
		}
		jobs = append(jobs, job)
	}
	return jobs
}

// addContainers copies the job's container and services. Images may use
// the job's variables, such as golang:${HERO_MATRIX_GO}, so a matrix can
// pick the image.
func addContainers(job *Job, cj *config.Job) {
	expand := func(s string) string { return os.Expand(s, func(k string) string { return job.Env[k] }) }
	if cj.Container != nil {
		job.Container = expand(cj.Container.Image)
	}
	for _, name := range slices.Sorted(maps.Keys(cj.Services)) {
		svc := cj.Services[name]
		job.Services = append(job.Services, Service{
			Name: name, Image: expand(svc.Image), Env: maps.Clone(svc.Env),
			Ports: slices.Clone(svc.Ports), Health: svc.Health,
		})
	}
}

func buildStep(cs *config.Step) Step {
	name := cmp.Or(cs.Name, firstLine(cs.Run), cs.Uses)
	return Step{
		Name:         name,
		ID:           cs.ID,
		Run:          cs.Run,
		Uses:         cs.Uses,
		With:         maps.Clone(cs.With),
		If:           cs.If,
		Env:          maps.Clone(cs.Env),
		Timeout:      orDefault(cs.Timeout, DefaultStepTimeout),
		AllowFailure: cs.AllowFailure,
		WorkingDir:   cs.WorkingDir,
		Inputs:       slices.Clone(cs.Inputs),
	}
}

// mergeEnv returns a new map with later maps overriding earlier ones.
func mergeEnv(layers ...map[string]string) map[string]string {
	env := map[string]string{}
	for _, layer := range layers {
		maps.Copy(env, layer)
	}
	return env
}

// firstLine shortens a command to a readable step name.
func firstLine(cmd string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(cmd), "\n")
	if len(line) > 60 {
		line = line[:57] + "..."
	}
	return line
}

func orDefault(d config.Duration, fallback time.Duration) time.Duration {
	if d == 0 {
		return fallback
	}
	return time.Duration(d)
}
