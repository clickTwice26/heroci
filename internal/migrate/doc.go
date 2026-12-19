// Package migrate turns GitHub Actions workflows into a hero.yml.
//
// Convert reads the workflow files of a repository and returns a
// config.File together with a Report. The report lists everything the
// workflows held, sorted three ways: converted one to one, mapped to
// something that works differently (with the reason), or left for a
// person to finish (with a link to the docs). Nothing is dropped without
// an entry in the report.
//
// heroci reads a single hero.yml, so several workflows are merged into
// one file; jobs keep to their workflow's events with an `if:`.
//
// This package only converts text. It does not run anything, talk to
// GitHub or write files: the CLI and the MCP server do that.
package migrate
