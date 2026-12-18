// Package contrib holds files heroci installs on servers, embedded so the
// hero binary can install them itself (hero connect).
package contrib

import _ "embed"

// SystemdUnit is contrib/systemd/hero.service.
//
//go:embed systemd/hero.service
var SystemdUnit string

// AgentUnit is contrib/systemd/hero-agent.service, for `hero agent run`.
//
//go:embed systemd/hero-agent.service
var AgentUnit string
