// Package apps lets heroci deploy an app to the server it runs on itself.
//
// hero serve runs locked down (contrib/systemd/hero.service): it can write
// only to its data directory, and it cannot gain privileges, so sudo does
// not work. An administrator opens exactly what one app needs with Allow:
//
//   - its folder: writable by heroci, readable by the app's group;
//   - a socket that restarts its service, and can do nothing else. systemd
//     runs the restart as root, outside heroci's sandbox.
//
// AllowProxy does the same for the traffic of one nginx, HAProxy or
// Traefik upstream: heroci says which address gets which share, and a
// helper running as root writes the file. heroci never writes it itself,
// because a whole nginx configuration can do anything root can.
//
// The package does not deploy anything: see package deploy.
package apps
