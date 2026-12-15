package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/clickTwice26/heroci/internal/pipeline"
)

func runPlan(_ context.Context, app *App, args []string) error {
	fs := app.newFlags("plan")
	file := fileFlag(fs)
	asJSON := fs.Bool("json", false, "print the plan as JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	plan, err := app.buildPlan(*file, fs.Args())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(app, plan)
	}
	printPlan(app, plan)
	return nil
}

// buildPlan loads hero.yml and builds a plan for the given jobs (all if none).
func (a *App) buildPlan(file string, jobs []string) (*pipeline.Plan, error) {
	f, err := a.loadConfig(file)
	if err != nil {
		return nil, err
	}
	return pipeline.Build(f, jobs)
}

// printPlan shows jobs grouped by stage: jobs in the same stage can run
// at the same time; each stage waits for what it needs from earlier ones.
func printPlan(app *App, plan *pipeline.Plan) {
	stages := 0
	for _, job := range plan.Jobs {
		stages = max(stages, job.Stage+1)
	}
	fmt.Fprintf(app.Stdout, "%d job(s) in %d stage(s)\n", len(plan.Jobs), stages)

	for stage := range stages {
		fmt.Fprintf(app.Stdout, "\nStage %d\n", stage+1)
		for _, job := range plan.Jobs {
			if job.Stage == stage {
				printJob(app, job)
			}
		}
	}
}

func printJob(app *App, job *pipeline.Job) {
	fmt.Fprintf(app.Stdout, "  %s  (timeout %s)\n", job.ID, job.Timeout)
	if len(job.Needs) > 0 {
		fmt.Fprintf(app.Stdout, "    needs: %s\n", strings.Join(job.Needs, ", "))
	}
	if job.If != "" {
		fmt.Fprintf(app.Stdout, "    if: %s\n", job.If)
	}
	for i, step := range job.Steps {
		fmt.Fprintf(app.Stdout, "    %d. %s\n", i+1, step.Name)
	}
}
