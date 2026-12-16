// Command verify checks a release's SHA256SUMS signature and every file it
// lists, the way hero upgrade will: the release workflow runs it before
// publishing. Usage: verify <public key> <SHA256SUMS> <SHA256SUMS.sig>
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/clickTwice26/heroci/internal/upgrade"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "verify:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("usage: verify <public key> <SHA256SUMS> <SHA256SUMS.sig>")
	}
	sums, err := os.ReadFile(args[1]) //nolint:gosec // a release tool: reads the files it is given
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(args[2]) //nolint:gosec // as above
	if err != nil {
		return err
	}
	for _, line := range strings.Split(strings.TrimSpace(string(sums)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return fmt.Errorf("bad line in %s: %q", args[1], line)
		}
		binary, err := os.ReadFile(fields[1]) //nolint:gosec // as above
		if err != nil {
			return err
		}
		if err := upgrade.Verify(args[0], sums, sig, fields[1], binary); err != nil {
			return err
		}
		fmt.Println("ok", fields[1])
	}
	return nil
}
