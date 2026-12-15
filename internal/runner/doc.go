// Package runner executes a pipeline.Plan.
//
// Exec runs one shell command safely: in its own process group, with a
// timeout, and with every process it started stopped afterwards (SIGTERM,
// a grace period, then SIGKILL for the whole group). No step can leave
// processes behind or run forever.
//
// Run executes a whole plan: jobs start as soon as the jobs they need have
// finished, independent jobs run in parallel, and `if:` conditions decide
// whether a job or step runs.
package runner
