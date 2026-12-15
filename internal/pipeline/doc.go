// Package pipeline turns a validated hero.yml into a Plan: the exact list of
// jobs to run, with matrices expanded, defaults filled in and dependencies
// resolved.
//
// A Plan is plain data. It does not run anything (package runner does), so it
// can be printed by `hero plan`, sent to the server, or checked in tests.
package pipeline
