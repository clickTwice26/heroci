package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"

	"github.com/clickTwice26/heroci/internal/apps"
	"github.com/clickTwice26/heroci/internal/errcode"
)

// runApp is `hero app allow`, for an administrator of the server, and
// `hero app restart`, for `restart:` in hero.yml.
func runApp(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("app")
	to := fs.String("to", "", "allow: the folder releases go to, the same as to: in hero.yml")
	group := fs.String("group", "", "allow: who may read the releases (default: the group the service runs as)")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(args) != 2 {
		return errcode.New(errcode.Usage, "use: sudo hero app allow <service> --to <folder> | hero app restart <service>")
	}
	switch args[0] {
	case "allow":
		return allowApp(ctx, app, args[1], *to, *group)
	case "restart":
		service := strings.TrimSuffix(args[1], ".service")
		return apps.Restart(ctx, apps.SocketPath(service), service, app.Stdout)
	}
	return errcode.New(errcode.Usage, "unknown action %q; use allow or restart", args[0])
}

func allowApp(ctx context.Context, app *App, service, to, group string) error {
	access, err := apps.NewAccess(service, to)
	if err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return errcode.New(errcode.Usage, "run it with sudo: it changes systemd's configuration")
	}
	if err := apps.Allow(ctx, app.server(), access, group); err != nil {
		return err
	}
	fmt.Fprintf(app.Stdout, "\nIn hero.yml:\n    provider: release\n    to: %s\n    restart: hero app restart %s\n", access.Dir, access.Service)
	return nil
}

// server is this machine, for the commands that set it up.
func (a *App) server() apps.System {
	return apps.System{Run: runProgram, Own: ownByHero,
		Printf: func(format string, args ...any) { fmt.Fprintf(a.Stdout, "  "+format+"\n", args...) }}
}

func runProgram(ctx context.Context, argv ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", errcode.Wrap(errcode.AppAccess, err, "%s: %s", strings.Join(argv, " "), strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// ownByHero gives dir to the user hero serve runs as, and to group.
func ownByHero(dir, group string) error {
	u, err := user.Lookup("hero")
	if err != nil {
		return err
	}
	g, err := user.LookupGroup(group)
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(g.Gid)
	if err != nil {
		return err
	}
	return os.Chown(dir, uid, gid)
}
