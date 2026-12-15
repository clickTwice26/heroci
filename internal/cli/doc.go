// Package cli implements the `hero` command line.
//
// Each command lives in its own file and has a name, a one-line summary and
// a run function. Commands parse their own flags with the standard library's
// flag package, so there is no framework to learn.
//
// Exit codes are part of the public interface, so scripts and AI agents can
// rely on them:
//
//	0  success
//	1  the command ran and failed (for example, a pipeline job failed)
//	2  usage error (unknown command or bad flags)
//	3  invalid configuration (hero.yml)
package cli
