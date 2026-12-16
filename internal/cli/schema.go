package cli

import (
	"context"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/schema"
)

// runSchema prints the JSON Schema of hero.yml or server.yml, for editors
// (yaml-language-server) and AI agents.
func runSchema(_ context.Context, app *App, args []string) error {
	fs := app.newFlags("schema")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	name := "hero"
	if len(args) > 0 {
		name = strings.TrimSuffix(strings.TrimSuffix(args[0], ".yml"), ".yaml")
	}
	data, ok := schema.Get(name)
	if !ok {
		return errcode.New(errcode.Usage, "no schema %q; choose one of: %s", name, strings.Join(schema.Names, ", "))
	}
	_, err = app.Stdout.Write(data)
	return err
}
