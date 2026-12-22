package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Exit codes. See doc.go.
const (
	ExitOK            = 0
	ExitFailure       = 1
	ExitUsage         = 2
	ExitInvalidConfig = 3
)

// App holds everything commands need from the outside world, so commands
// never touch globals such as os.Stdout and are easy to test.
type App struct {
	Version string
	Dir     string // working directory
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Getenv  func(key string) string // os.Getenv; nil means an empty environment
	// ReleaseKey is the base64 Ed25519 public key releases are signed
	// with, set at build time. hero upgrade trusts only what it signed.
	ReleaseKey string
}

// env returns an environment variable, or "" if unset.
func (a *App) env(key string) string {
	if a.Getenv == nil {
		return ""
	}
	return a.Getenv(key)
}

type command struct {
	name    string
	usage   string // arguments shown after the name, e.g. "[code]"
	summary string
	run     func(ctx context.Context, app *App, args []string) error
}

func (a *App) commands() []command {
	return []command{
		{"validate", "", "Check hero.yml for mistakes", runValidate},
		{"plan", "[job...]", "Show which jobs would run, in which order", runPlan},
		{"run", "[job...]", "Run the pipeline on this machine", runRun},
		{"status", "[run]", "List recent runs on the server, or show one", runStatus},
		{"logs", "<run>", "Print a run's log; -f follows it live", runLogs},
		{"cancel", "<run>", "Cancel a queued or running run", runCancel},
		{"agent", "join URL TOKEN | run", "Make this machine run jobs for a server (labels, mTLS)", runAgent},
		{"agents", "[list | add NAME --labels a,b | revoke NAME]", "Manage the machines that run jobs for the server", runAgents},
		{"approvals", "", "List deploys waiting for a person's approval", runApprovals},
		{"approve", "<run>", "Let a deploy that waits for approval go ahead", runApprove},
		{"reject", "<run>", "Refuse a deploy that waits for approval; the run fails", runReject},
		{"artifacts", "<run>", "List a run's artifacts, or download one job's with --job", runArtifacts},
		{"rerun", "<run>", "Run the same commit again", runRerun},
		{"deploys", "", "List recent deploys on the server", runDeploys},
		{"envs", "", "Show what is live in each environment", runEnvs},
		{"freeze", "<env>", "Stop all deploys to an environment", runFreeze(true)},
		{"unfreeze", "<env>", "Allow deploys again (also resumes paused automatic deploys)", runFreeze(false)},
		{"secrets", "[list | set NAME | rm NAME]", "Manage the secrets builds and deploys get; values are read from stdin and never shown", runSecrets},
		{"app", "allow SERVICE --to DIR | restart SERVICE", "Let heroci deploy and restart one app on its own server", runApp},
		{"proxy", "allow NAME --type nginx|haproxy|traefik", "Let heroci move one upstream's traffic on its own server", runProxy},
		{"notify", "[list | test CHANNEL]", "Show the notification channels of server.yml, or send a test message to one", runNotify},
		{"keygen", "<file>", "Create the key that seals secrets on the server", runKeygen},
		{"serve", "", "Run the heroci server daemon", runServe},
		{"connect", "<user@host>", "Install heroci on a Linux server over SSH and start it (shows each step first)", runConnect},
		{"doctor", "", "Check that heroci works: on the server, its files; with --server, the connection and the server", runDoctor},
		{"support-bundle", "", "Write a file for whoever helps you with this server: checks, config and logs, secrets masked", runSupportBundle},
		{"upgrade", "", "Upgrade hero on this server to a signed release, rolling back if it does not start", runUpgrade},
		{"backup", "", "Back up the server's database and config (run on the server; it may keep running)", runBackup},
		{"restore", "<file>", "Restore a backup on this server (stop hero serve first)", runRestore},
		{"rpc", "", "Connect stdin/stdout to the local server (used by the CLI over SSH)", runRPC},
		{"version", "", "Print the hero version", runVersion},
		{"explain", "[code]", "Explain an error code, or list all codes", runExplain},
		{"mcp", "", "Serve AI agents over MCP on stdin/stdout: docs, config checks and, with --server, runs", runMCP},
		{"compare", "", "Show heroci's results next to GitHub Actions' on the same commits (for shadow mode)", runCompare},
		{"migrate", "github-actions", "Convert GitHub Actions workflows into hero.yml, with a report of what needs a person", runMigrate},
		{"schema", "[hero|server]", "Print the JSON Schema of hero.yml or server.yml", runSchema},
		{"docs", "", "Open the documentation in a browser (works offline); --print and --search for the terminal", runDocs},
		{"help", "[command]", "Show help for hero or a command", runHelp},
	}
}

// Run executes the command named by args[0] and returns the exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		a.printUsage()
		return ExitUsage
	}
	name, rest := args[0], args[1:]
	switch name {
	case "-h", "--help":
		name = "help"
	case "-v", "--version":
		name = "version"
	}

	cmd, ok := a.find(name)
	if !ok {
		fmt.Fprintf(a.Stderr, "hero: unknown command %q\n\n", name)
		a.printUsage()
		return ExitUsage
	}
	return a.exitCode(cmd.run(ctx, a, rest))
}

func (a *App) find(name string) (command, bool) {
	for _, c := range a.commands() {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

// exitCode prints err (if any) and maps it to an exit code.
func (a *App) exitCode(err error) int {
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return ExitOK
	}
	fmt.Fprintf(a.Stderr, "error: %v\n", err)

	code, ok := errcode.Of(err)
	if !ok {
		return ExitFailure
	}
	fmt.Fprintf(a.Stderr, "  %s — run `hero explain %s` or see %s\n", code, code, errcode.DocsURL(code))

	switch {
	case code == errcode.Usage:
		return ExitUsage
	case strings.HasPrefix(string(code), "HERO-E1"):
		return ExitInvalidConfig
	default:
		return ExitFailure
	}
}

func (a *App) printUsage() {
	fmt.Fprintln(a.Stderr, "Usage: hero <command> [flags] [arguments]")
	fmt.Fprintln(a.Stderr, "\nCommands:")
	for _, c := range a.commands() {
		fmt.Fprintf(a.Stderr, "  %-10s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(a.Stderr, "\nRun `hero help <command>` for details.")
}

// newFlags returns a flag set that reports errors instead of exiting.
func (a *App) newFlags(cmd string) *flag.FlagSet {
	fs := flag.NewFlagSet("hero "+cmd, flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	return fs
}

// listFlag is a flag that may be given more than once, like --input.
type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ", ") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

// parseFlags parses args and turns flag errors into usage errors.
func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errcode.Wrap(errcode.Usage, err, "bad flags")
	}
	return nil
}

// parseArgs is parseFlags allowing flags after other arguments, so
// "hero logs 42 -f" works like "hero logs -f 42". It returns the
// arguments that are not flags.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := parseFlags(fs, args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return rest, nil
		}
		rest, args = append(rest, args[0]), args[1:]
	}
}
