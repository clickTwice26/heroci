package config

import (
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
)

// Matrix runs a job once per combination of values, as GitHub Actions'
// strategy.matrix does:
//
//	matrix:
//	  go: ["1.26", "1.27"]
//	  os: [linux, mac]
//	  exclude: [{go: "1.26", os: mac}]           # drop combinations
//	  include: [{go: "1.27", experimental: yes}] # add values, or combinations
//
// Include and exclude are read as on GitHub; package pipeline expands them.
type Matrix struct {
	Values  map[string][]string // every key but include and exclude
	Include []map[string]string
	Exclude []map[string]string
}

// IsZero tells the YAML encoder to leave an empty matrix out.
func (m Matrix) IsZero() bool {
	return len(m.Values) == 0 && len(m.Include) == 0 && len(m.Exclude) == 0
}

// UnmarshalYAML reads the keys, with include and exclude set apart.
func (m *Matrix) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: a matrix maps keys to lists of values", node.Line)
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i].Value, node.Content[i+1]
		var err error
		switch key {
		case "include":
			err = value.Decode(&m.Include)
		case "exclude":
			err = value.Decode(&m.Exclude)
		default:
			var list []string
			if err = value.Decode(&list); err == nil {
				if m.Values == nil {
					m.Values = map[string][]string{}
				}
				m.Values[key] = list
			}
		}
		if err != nil {
			return fmt.Errorf("matrix.%s: %w", key, err)
		}
	}
	return nil
}

// MarshalYAML writes the keys in order, then include and exclude.
func (m Matrix) MarshalYAML() (any, error) {
	node := &yaml.Node{Kind: yaml.MappingNode}
	add := func(key string, value any) error {
		var v yaml.Node
		if err := v.Encode(value); err != nil {
			return err
		}
		node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, &v)
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(m.Values)) {
		if err := add(key, m.Values[key]); err != nil {
			return nil, err
		}
	}
	if len(m.Include) > 0 {
		if err := add("include", m.Include); err != nil {
			return nil, err
		}
	}
	if len(m.Exclude) > 0 {
		if err := add("exclude", m.Exclude); err != nil {
			return nil, err
		}
	}
	return node, nil
}
