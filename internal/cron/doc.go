// Package cron reads the five-field cron expressions of hero.yml's
// `on.schedule` and finds the times they fire.
//
// Fields are minute, hour, day of month, month and day of week (0 or 7 is
// Sunday). Each field takes "*", a number, a range "1-5", a list "1,3,5"
// and steps "*/15" or "0-30/10". The shortcuts @hourly, @daily (also
// @midnight), @weekly, @monthly and @yearly (also @annually) work too.
// As in classic cron, when both day fields are restricted, a day matches
// if either matches. Times are in UTC, so schedules do not shift with
// daylight saving time.
package cron
