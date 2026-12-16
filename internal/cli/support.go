package cli

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/support"
)

// runSupportBundle writes what someone helping with this server needs.
func runSupportBundle(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("support-bundle")
	configPath := fs.String("config", server.DefaultConfigPath, "path to server.yml")
	out := fs.String("out", "hero-support-"+time.Now().UTC().Format("20060102T150405Z")+".tar.gz", "file to write")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create %s: %w", *out, err)
	}
	names, err := support.Write(ctx, support.Source{ConfigPath: *configPath, HeroVersion: app.Version}, f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(*out)
		return err
	}
	fmt.Fprintf(app.Stdout, "support bundle written to %s\n", *out)
	for _, name := range names {
		fmt.Fprintf(app.Stdout, "  %s\n", name)
	}
	fmt.Fprintf(app.Stdout, "Secret values are masked as ***. Read it before you share it: tar -xzf %s\n", *out)
	return nil
}
