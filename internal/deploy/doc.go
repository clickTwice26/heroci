// Package deploy puts a successful run into an environment, safely.
//
// A deploy goes through fixed steps, each written to a journal first:
//
//	prepare → migrate → activate → verify ──▶ success
//	                       │          │
//	                       └──────────┴──▶ rollback to the last good release
//
// Nothing that users see changes before activate, so a failure in prepare
// or migrate leaves the old release running untouched. A failure after
// activate (a failing health check, a timeout, heroci crashing) switches
// back to the last release that passed its health check.
//
// Providers do the provider-specific work (copy files and switch a
// symlink, or run your own scripts); the health check, journal, locking,
// freeze and circuit breaker are the same for all of them and live here.
package deploy
