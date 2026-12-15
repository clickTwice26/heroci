package errcode

// Code ranges:
//
//	E0xxx  command line usage
//	E1xxx  pipeline configuration (hero.yml)
//	E12xx  expressions (if:)
//	E2xxx  running jobs and steps
//	E3xxx  server: webhooks, state, workspaces
const (
	Usage Code = "HERO-E0001"

	ConfigNotFound   Code = "HERO-E1001"
	ConfigSyntax     Code = "HERO-E1002"
	ConfigInvalid    Code = "HERO-E1003"
	ConfigVersion    Code = "HERO-E1004"
	UnknownJob       Code = "HERO-E1101"
	DependencyCycle  Code = "HERO-E1102"
	ExpressionSyntax Code = "HERO-E1201"
	ExpressionEval   Code = "HERO-E1202"

	StepFailed  Code = "HERO-E2001"
	StepTimeout Code = "HERO-E2002"
	JobSkipped  Code = "HERO-E2003"
	RunFailed   Code = "HERO-E2004"

	WebhookSignature Code = "HERO-E3001"
	WebhookPayload   Code = "HERO-E3002"
	ServerConfig     Code = "HERO-E3003"
	GitFetch         Code = "HERO-E3004"
)

// table is the documentation of every code. Keep it sorted by code.
var table = []Info{
	{Usage, "Invalid command line usage",
		"Check the command and its flags with `hero help <command>`."},

	{ConfigNotFound, "Pipeline file not found",
		"heroci looks for hero.yml in the current directory. Create one with the example in the README, or pass --file."},
	{ConfigSyntax, "Pipeline file is not valid YAML",
		"Fix the YAML syntax at the reported line. A common cause is mixing tabs and spaces for indentation."},
	{ConfigInvalid, "Pipeline file has invalid settings",
		"Each problem is listed with its line number. Unknown keys are usually typos; compare with the hero.yml reference."},
	{ConfigVersion, "Unsupported pipeline file version",
		"Set `version: 1` at the top of hero.yml. Newer versions need a newer hero binary."},
	{UnknownJob, "Unknown job",
		"A job listed in `needs:` or on the command line does not exist. Check the spelling against the `jobs:` section."},
	{DependencyCycle, "Jobs depend on each other in a cycle",
		"Jobs in a cycle can never start. Remove one of the `needs:` entries listed in the message."},
	{ExpressionSyntax, "Invalid `if:` expression",
		"Expressions support ==, !=, &&, ||, !, parentheses, 'quoted strings', true/false and the functions success(), failure(), always()."},
	{ExpressionEval, "`if:` expression could not be evaluated",
		"The expression uses a name that does not exist. Available names: event, branch, sha, job, matrix.<key>."},

	{StepFailed, "A step failed",
		"The step's command exited with a non-zero status. Read the step's log output above the error."},
	{StepTimeout, "A step timed out",
		"The step ran longer than its timeout and was stopped. Raise `timeout:` on the step or find why it hangs."},
	{JobSkipped, "A job was skipped",
		"A job is skipped when a job it needs failed, or when its `if:` condition is false."},
	{RunFailed, "The pipeline failed",
		"At least one job failed. The summary lists which ones; their logs explain why."},

	{WebhookSignature, "Webhook signature is missing or wrong",
		"The webhook secret in GitHub must equal `webhook_secret` for the repository in server.yml. Copy it again into the GitHub webhook settings."},
	{WebhookPayload, "Webhook payload could not be read",
		"Set the GitHub webhook content type to application/json. Payloads over the size limit are rejected."},
	{ServerConfig, "Server configuration is invalid",
		"Fix the reported problem in server.yml, then restart hero serve. `hero serve --check` validates without starting."},
	{GitFetch, "Could not fetch the repository",
		"Check that the server can reach the clone URL and has read access (deploy key or token)."},
}
