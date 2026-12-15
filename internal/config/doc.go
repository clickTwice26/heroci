// Package config reads and validates hero.yml, the pipeline file of a repository.
//
// Load and Parse return a *File only when the whole file is valid. Every
// problem is reported at once, each with its line number, so a user (or an AI
// agent) can fix them all in one go. Unknown keys are rejected: they are
// almost always typos, and silently ignoring them would hide mistakes.
//
// This package only describes what the user wrote. Turning it into something
// runnable (matrix expansion, ordering) is the job of package pipeline.
package config
