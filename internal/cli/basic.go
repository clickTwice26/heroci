package cli

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/clickTwice26/heroci/internal/errcode"
)

func runVersion(_ context.Context, app *App, args []string) error {
	fs := app.newFlags("version")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	fmt.Fprintf(app.Stdout, "hero %s\n", app.Version)
	return nil
}

func runHelp(_ context.Context, app *App, args []string) error {
	if len(args) == 0 {
		app.printUsage()
		return nil
	}
	cmd, ok := app.find(args[0])
	if !ok {
		return errcode.New(errcode.Usage, "unknown command %q", args[0])
	}
	fmt.Fprintf(app.Stdout, "Usage: hero %s %s\n\n%s\n", cmd.name, cmd.usage, cmd.summary)
	fmt.Fprintln(app.Stdout, "\nFlags:")
	// Running the command with -h prints its flags and changes nothing.
	_ = cmd.run(context.Background(), &App{Stdout: app.Stdout, Stderr: app.Stdout}, []string{"-h"})
	return nil
}

func runExplain(_ context.Context, app *App, args []string) error {
	fs := app.newFlags("explain")
	asJSON := fs.Bool("json", false, "print as JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	infos := errcode.All()
	if fs.NArg() > 0 {
		info, ok := errcode.Lookup(errcode.Code(fs.Arg(0)))
		if !ok {
			return errcode.New(errcode.Usage, "unknown error code %q", fs.Arg(0))
		}
		infos = []errcode.Info{info}
	}

	if *asJSON {
		return writeJSON(app, infos)
	}
	for _, info := range infos {
		fmt.Fprintf(app.Stdout, "%s  %s\n", info.Code, info.Title)
		if fs.NArg() > 0 {
			fmt.Fprintf(app.Stdout, "\n%s\n\nDocs: %s\n", info.Help, errcode.DocsURL(info.Code))
		}
	}
	return nil
}

func writeJSON(app *App, v any) error {
	enc := json.NewEncoder(app.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
