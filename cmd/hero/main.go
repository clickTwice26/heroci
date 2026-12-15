// Command hero is the single binary of heroci: the CLI on a developer's
// computer and, later, the daemon and agent on servers.
package main

import (
	"fmt"
	"os"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	fmt.Fprintf(os.Stdout, "hero %s\n", version)
}
