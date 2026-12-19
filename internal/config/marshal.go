package config

import (
	"bytes"
	"fmt"

	"gopkg.in/yaml.v3"
)

// Marshal writes f as hero.yml, in the order of the File struct and
// without empty keys, indented by two spaces. It does not validate f:
// pass the result to Parse for that.
func Marshal(f *File) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(f); err != nil {
		return nil, fmt.Errorf("encode hero.yml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("encode hero.yml: %w", err)
	}
	// yaml.v3 quotes the key "on", which YAML 1.1 read as true. heroci
	// reads YAML 1.2, and every hero.yml in the docs writes it bare.
	return bytes.Replace(buf.Bytes(), []byte("\n\"on\":"), []byte("\non:"), 1), nil
}
