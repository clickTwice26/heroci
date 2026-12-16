// Command hero is the single binary of heroci: the CLI on a developer's
// computer, and the daemon on servers.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/clickTwice26/heroci/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// releaseKey is the release signing public key (base64 Ed25519), set at
// build time with -ldflags "-X main.releaseKey=...". Without it, hero
// upgrade installs only a binary given with --binary.
var releaseKey = ""

func main() {
	os.Exit(run())
}

// run is separate from main so deferred calls run before os.Exit.
func run() int {
	// Ctrl-C or SIGTERM cancels the context; running steps are then stopped cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hero: cannot read the working directory: %v\n", err)
		return cli.ExitFailure
	}

	app := &cli.App{
		Version: version,
		Dir:     dir,
		Stdin:   os.Stdin,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Getenv:  os.Getenv,

		ReleaseKey: releaseKey,
	}
	return app.Run(ctx, os.Args[1:])
}
