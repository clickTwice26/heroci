package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/clickTwice26/heroci/internal/apps"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/proxy"
)

// runProxy is `hero proxy allow`, for an administrator of the server, and
// `hero proxy apply`, which systemd runs as root when heroci moves the
// traffic.
func runProxy(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("proxy")
	kind := fs.String("type", "", "nginx, haproxy or traefik")
	file := fs.String("file", "", "the file heroci's helper writes (default: in the proxy's usual folder)")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(args) != 2 || (args[0] != "allow" && args[0] != "apply") {
		return errcode.New(errcode.Usage, "use: sudo hero proxy allow <name> --type nginx|haproxy|traefik [--file <path>]")
	}
	access, err := apps.NewProxyAccess(*kind, args[1], *file)
	if err != nil {
		return err
	}
	if args[0] == "apply" {
		return proxy.Apply(ctx, access, os.Stdin, app.Stdout)
	}
	if os.Geteuid() != 0 {
		return errcode.New(errcode.Usage, "run it with sudo: it changes systemd's configuration")
	}
	if err := apps.AllowProxy(ctx, app.server(), access); err != nil {
		return err
	}
	fmt.Fprintf(app.Stdout, "\nIn hero.yml, under strategy:\n    proxy: { type: %s, name: %s }\n", access.Type, access.Name)
	return nil
}
