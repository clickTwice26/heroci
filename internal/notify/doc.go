// Package notify tells people what happened: a build failed, a deploy went
// live or was rolled back, an approval is waiting. It sends to Slack,
// Discord, email and plain webhooks.
//
// The store records an event in the same transaction as the change it
// describes. The Sender turns each event into one notification per channel
// that wants it, and delivers those with retries for a day. So a chat
// service that is down never slows a run or a deploy, and never blocks the
// other channels. A crash between sending and recording may send a message
// twice; it never loses one.
package notify
