package errcode

// Code ranges:
//
//	E0xxx  command line usage
//	E1xxx  pipeline configuration (hero.yml)
//	E12xx  expressions (if:)
//	E13xx  run inputs
//	E14xx  migrating from other CI systems
//	E2xxx  running jobs and steps
//	E3xxx  server: webhooks, state, workspaces
//	E4xxx  talking to the server: connection, protocol, requests
//	E5xxx  GitHub
//	E6xxx  secrets, backups, installs and upgrades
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
	InputInvalid     Code = "HERO-E1301"
	MigrateInput     Code = "HERO-E1401"
	MigrateOutput    Code = "HERO-E1402"

	StepFailed      Code = "HERO-E2001"
	StepTimeout     Code = "HERO-E2002"
	JobSkipped      Code = "HERO-E2003"
	RunFailed       Code = "HERO-E2004"
	ContainerEngine Code = "HERO-E2101"
	NoRunner        Code = "HERO-E2102"

	WebhookSignature Code = "HERO-E3001"
	WebhookPayload   Code = "HERO-E3002"
	ServerConfig     Code = "HERO-E3003"
	GitFetch         Code = "HERO-E3004"

	ServerUnreachable  Code = "HERO-E4001"
	Protocol           Code = "HERO-E4002"
	UnsupportedRequest Code = "HERO-E4003"
	RunNotFound        Code = "HERO-E4004"
	RunFinished        Code = "HERO-E4005"
	Internal           Code = "HERO-E4006"
	ApprovalNotFound   Code = "HERO-E4007"
	ApprovalDecided    Code = "HERO-E4008"

	GitHubAuth Code = "HERO-E5001"
	GitHubAPI  Code = "HERO-E5002"

	SecretsKey    Code = "HERO-E6001"
	SecretMissing Code = "HERO-E6002" //nolint:gosec // an error code, not a credential
	Backup        Code = "HERO-E6101"
	Upgrade       Code = "HERO-E6201"
	AppAccess     Code = "HERO-E6301"
	Notify        Code = "HERO-E6401"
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

	{InputInvalid, "Invalid run input",
		"A `--input name=value` does not match hero.yml's `on.manual.inputs`: the name is unknown, the value is not one of its `options`, or a `required` input is missing. `hero plan` lists the inputs."},
	{MigrateInput, "No workflow to migrate",
		"`hero migrate github-actions` found no workflow to convert, or could not read one. It reads `.github/workflows/*.yml` (and `.yaml`) under the current directory; use `--dir` for another folder and `--workflow` to pick files. A file that is not valid YAML must be fixed first: GitHub would refuse it too."},
	{MigrateOutput, "hero.yml already exists",
		"`hero migrate` does not overwrite a pipeline file. Look at the result first with `--out -`, write it elsewhere with `--out FILE`, or replace the file with `--force`."},
	{StepFailed, "A step failed",
		"The step's command exited with a non-zero status. Read the step's log output above the error."},
	{StepTimeout, "A step timed out",
		"The step ran longer than its timeout and was stopped. Raise `timeout:` on the step or find why it hangs."},
	{JobSkipped, "A job was skipped",
		"A job is skipped when a job it needs failed, or when its `if:` condition is false."},
	{RunFailed, "The pipeline failed",
		"At least one job failed. The summary lists which ones; their logs explain why."},

	{ContainerEngine, "A container could not be started or used",
		"Jobs with `container:` or `services:` need docker or podman on the machine that runs them, and the image must exist or be pullable. The message has the engine's own error. Set HERO_CONTAINER_ENGINE to choose the engine's path."},
	{NoRunner, "No machine can run the job",
		"The job's runs_on lists labels that neither the server nor any connected hero agent has. `hero agents` lists agents and their labels; add one with `hero agents add`, or change runs_on."},
	{WebhookSignature, "Webhook signature is missing or wrong",
		"The webhook secret in GitHub must equal the content of `webhook_secret_file` for the repository in server.yml. Copy it again into the GitHub webhook settings."},
	{WebhookPayload, "Webhook payload could not be read",
		"Set the GitHub webhook content type to application/json. Payloads over the size limit are rejected."},
	{ServerConfig, "Server configuration is invalid",
		"Fix the reported problem in server.yml, then restart hero serve. `hero serve --check` validates without starting."},
	{GitFetch, "Could not fetch the repository",
		"Check that the server can reach the clone URL and has read access (deploy key or token)."},

	{ServerUnreachable, "Could not reach the heroci server",
		"Check --server (or HERO_SERVER), that `ssh <server>` works without a password prompt, and that hero serve is running there (`systemctl status hero`)."},
	{Protocol, "Unexpected reply from the server",
		"The server sent something hero does not understand. Make sure the server and this computer run compatible hero versions (`hero version`)."},
	{UnsupportedRequest, "The server does not support this request",
		"The server runs an older hero version. Upgrade hero on the server."},
	{RunNotFound, "Run not found",
		"No run has this number. `hero status` lists recent runs."},
	{RunFinished, "The run has already finished",
		"Only queued or running runs can be cancelled. Use `hero rerun` to run it again."},
	{Internal, "The server could not complete the request",
		"Something failed on the server. Its log has the details: `journalctl -u hero`."},

	{ApprovalNotFound, "Nothing is waiting for approval",
		"The run is not waiting for an approval of this environment. `hero approvals` lists what is waiting; give --env when a run waits for more than one."},
	{ApprovalDecided, "The approval was already decided",
		"Someone approved or rejected it first, or it expired. `hero status <run>` shows who decided and when."},
	{GitHubAuth, "Could not sign in to GitHub",
		"Check `github.app_id` and `github.private_key_file` (or `github.token_file`) in server.yml, and that the GitHub App is installed on the repository."},
	{GitHubAPI, "GitHub refused a request",
		"heroci keeps retrying temporary failures. A permanent one usually means the GitHub App lacks a permission: it needs checks:write and contents:read."},

	{SecretsKey, "The secrets key is missing or invalid",
		"Create it once on the server with `sudo hero keygen /etc/hero/secrets.key` and `sudo chown hero: /etc/hero/secrets.key`, or point `secrets_key_file` in server.yml at it. Keep a copy somewhere safe: without it, stored secrets cannot be read."},
	{SecretMissing, "A secret listed in hero.yml is not set",
		"Set it with `hero secrets set NAME --repo owner/name` (the value is read from stdin), or remove it from `secrets:` in hero.yml. `hero secrets list` shows what is set."},
	{Backup, "The backup cannot be used",
		"Restore only from a file made by `hero backup`, with hero serve stopped. A damaged or incomplete archive is never restored; take another backup or use an older one (automatic snapshots are in <data_dir>/backups)."},
	{Upgrade, "The upgrade did not happen, or was rolled back",
		"hero upgrade only installs a release signed by the heroci release key, and puts the previous binary back if the new hero serve does not start. The message says which step failed; journalctl -u hero shows why hero serve did not start. The previous binary is /usr/local/bin/hero.previous."},
	{AppAccess, "heroci may not deploy or restart this app on its own server",
		"hero serve runs locked down: it writes only to its data directory and cannot use sudo. Let it deploy one app with `sudo hero app allow <service> --to <folder>` on the server, and restart it with `restart: hero app restart <service>` in hero.yml. For nginx, HAProxy and Traefik, use `sudo hero proxy allow <name> --type <proxy>`. See docs/deploy.md."},
	{Notify, "A notification could not be sent",
		"The message says what the service answered. Check the channel under `notify:` in server.yml and the secret file it names, restart hero serve after a change, then try `hero notify test <channel>`. See docs/notifications.md."},
}
