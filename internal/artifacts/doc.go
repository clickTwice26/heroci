// Package artifacts keeps the files jobs leave behind (hero.yml's
// `artifacts:`) on the server's disk, lists them and deletes them when
// they expire.
//
// Layout: <root>/<run ID>/<job>.tar.gz, with <job>.json beside it holding
// an Info. The archive is written first and the Info last, both renamed
// into place, so an Info always describes a complete archive.
package artifacts
