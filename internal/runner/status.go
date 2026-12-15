package runner

// Status is the outcome of a job.
type Status string

// Job outcomes.
const (
	Success   Status = "success"
	Failed    Status = "failed"
	Skipped   Status = "skipped"
	Cancelled Status = "cancelled"
)
