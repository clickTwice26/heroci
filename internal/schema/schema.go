// Package schema holds the JSON Schemas of hero.yml and server.yml, so
// editors and AI agents can check a file before it is committed or used.
// Tests compare them with the Go structs, key by key, so they cannot drift.
package schema

import (
	_ "embed"
	"slices"
)

var (
	//go:embed hero.schema.json
	heroSchema []byte
	//go:embed server.schema.json
	serverSchema []byte
)

// Names lists the schemas, for help texts.
var Names = []string{"hero", "server"}

// Get returns a schema by name ("hero" or "server").
func Get(name string) ([]byte, bool) {
	switch name {
	case "hero":
		return slices.Clone(heroSchema), true
	case "server":
		return slices.Clone(serverSchema), true
	}
	return nil, false
}
