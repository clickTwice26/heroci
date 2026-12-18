// Package container runs hero.yml's `container:` and `services:` with the
// docker or podman command line, so heroci needs no container SDK.
//
// Every container and network gets the label dev.heroci.owner, so one left
// behind by a crash can be found and removed (RemoveOwned). Environment
// values are passed through the engine's own environment ("-e NAME"),
// never on its command line, where any user could read them with ps.
package container
