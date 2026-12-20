package apps

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Access is what heroci may do for one app.
type Access struct {
	Service string // systemd service without ".service"
	Dir     string // the deploy's `to:`
}

// The values end up in unit files, so both are kept plain: no spaces, no
// quotes, and none of systemd's "%" and "@".
var (
	serviceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	appDir      = regexp.MustCompile(`^(/[A-Za-z0-9_][A-Za-z0-9._-]*){2,}$`)
)

// systemDirs never hold an app's releases. Some are the system's; the
// others are hidden from hero serve by its sandbox.
var systemDirs = []string{"bin", "boot", "dev", "etc", "home", "lib", "lib64", "proc", "root", "run", "sbin", "sys", "tmp", "usr"}

// NewAccess checks the service and folder an administrator named.
func NewAccess(service, dir string) (Access, error) {
	service = strings.TrimSuffix(service, ".service")
	if !serviceName.MatchString(service) || service == "hero" {
		return Access{}, errcode.New(errcode.Usage, "%q is not the name of an app's systemd service, such as myapp", service)
	}
	parts := strings.Split(strings.TrimPrefix(dir, "/"), "/")
	// Folders such as /var/lib are shared: taking them over breaks others.
	shared := parts[0] == "var" && len(parts) < 3
	if !appDir.MatchString(dir) || shared || slices.Contains(systemDirs, parts[0]) {
		return Access{}, errcode.New(errcode.Usage, "%q cannot hold an app's releases; use a folder of its own, such as /srv/%s", dir, service)
	}
	return Access{Service: service, Dir: dir}, nil
}

// socketDir is where the restart sockets are.
const socketDir = "/run/hero-apps"

// SocketPath is the socket that restarts a service.
func SocketPath(service string) string { return filepath.Join(socketDir, service+".sock") }

// restarted is the last line the socket answers when the restart worked.
const restarted = "restarted"

// file is a file Allow writes.
type file struct{ path, content string }

const unitDir = "/etc/systemd/system"

func (a Access) socketUnit() string { return "hero-restart-" + a.Service + ".socket" }

// dropIn makes the app's folder writable in hero serve's sandbox. The "-"
// lets hero serve start even if the folder is removed one day.
func (a Access) dropIn() file {
	return file{filepath.Join(unitDir, "hero.service.d", "app-"+a.Service+".conf"),
		"# Written by `hero app allow " + a.Service + "`.\n[Service]\nReadWritePaths=-" + a.Dir + "\n"}
}

// socketUnit is a socket only hero may connect to. systemd starts the
// service of the same name, as root, for each connection.
func socketUnit(description, path string) string {
	return `[Unit]
Description=` + description + `

[Socket]
ListenStream=` + path + `
SocketUser=hero
SocketMode=0600
DirectoryMode=0755
Accept=yes
MaxConnections=4
RemoveOnStop=true

[Install]
WantedBy=sockets.target
`
}

// restartUnits are a socket only hero may use, and the service systemd
// starts as root for each connection. Nothing the client sends is read.
func (a Access) restartUnits() []file {
	return []file{
		{filepath.Join(unitDir, a.socketUnit()), `# Written by ` + "`hero app allow " + a.Service + "`" + `.
` + socketUnit("Lets heroci restart "+a.Service, SocketPath(a.Service))},
		{filepath.Join(unitDir, "hero-restart-"+a.Service+"@.service"), `# Written by ` + "`hero app allow " + a.Service + "`" + `.
[Unit]
Description=Restarts ` + a.Service + ` for heroci
CollectMode=inactive-or-failed

[Service]
Type=oneshot
ExecStart=/bin/sh -c 'systemctl restart ` + a.Service + `.service && echo ` + restarted + `'
StandardInput=socket
StandardOutput=socket
StandardError=socket
TimeoutStartSec=5min
`},
	}
}
