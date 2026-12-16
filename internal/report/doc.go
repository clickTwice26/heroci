// Package report tells GitHub how runs are going, as check runs.
//
// It drains the store's outbox. Each pending report means "show this run's
// current state", so a delivery that is retried, or that races with a new
// state change, never shows GitHub an old state. Temporary failures
// (network, rate limits, GitHub outages) are retried with backoff for up to
// a day; reporting never blocks or fails a run.
package report
