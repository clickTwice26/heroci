// Package support writes a support bundle: what someone helping with a
// heroci server needs, and no secret.
//
// A bundle holds the hero version and system, the doctor checks,
// server.yml (which names key files but holds no key), a listing of the
// data directory, the recent runs and the end of hero serve's log. Every
// text in it passes through a masker built from every secret value the
// server holds (sealed secrets, webhook secrets, GitHub credentials), so
// a value that slipped into a log line shows as ***. The person sending
// a bundle can read every file in it first: it is plain text in a
// .tar.gz.
package support
