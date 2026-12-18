package contrib

import (
	"strings"
	"testing"
)

// The unit's hardening is promised in docs/server.md: keep it.
func TestUnitIsHardened(t *testing.T) {
	for _, line := range []string{
		"User=hero", "NoNewPrivileges=true", "ProtectSystem=strict", "ProtectHome=true", "PrivateTmp=true",
		"PrivateDevices=true", "ReadWritePaths=/var/lib/hero", "UMask=0027", "WatchdogSec=", "KillMode=control-group",
	} {
		if !strings.Contains(SystemdUnit, "\n"+line) {
			t.Errorf("hero.service lacks %s", line)
		}
	}
}

func TestAgentUnit(t *testing.T) {
	for _, line := range []string{"ExecStart=/usr/local/bin/hero agent run --dir /var/lib/hero-agent", "User=hero-agent", "Restart=always"} {
		if !strings.Contains(AgentUnit, line) {
			t.Errorf("hero-agent.service lacks %s", line)
		}
	}
}
