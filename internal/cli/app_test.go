package cli

import (
	"strings"
	"testing"
)

func TestAppUsage(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"app"}, "hero app allow <service>"},
		{[]string{"app", "stop", "myapp"}, "unknown action"},
		{[]string{"app", "allow", "myapp"}, "cannot hold an app's releases"},
		{[]string{"app", "allow", "myapp", "--to", "/etc/myapp"}, "cannot hold an app's releases"},
		{[]string{"app", "restart", "no-such-app"}, "sudo hero app allow no-such-app"},
	} {
		code, _, errOut := runCLI(t, t.TempDir(), tt.args...)
		if code == ExitOK || !strings.Contains(errOut, tt.want) {
			t.Errorf("%v: exit %d, %q; want %q", tt.args, code, errOut, tt.want)
		}
	}
}

func TestProxyUsage(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"proxy"}, "hero proxy allow <name>"},
		{[]string{"proxy", "allow", "web"}, "--type nginx, haproxy or traefik"},
		{[]string{"proxy", "allow", "web", "--type", "nginx", "--file", "/etc/passwd"}, "ending in .conf"},
	} {
		code, _, errOut := runCLI(t, t.TempDir(), tt.args...)
		if code == ExitOK || !strings.Contains(errOut, tt.want) {
			t.Errorf("%v: exit %d, %q; want %q", tt.args, code, errOut, tt.want)
		}
	}
}
