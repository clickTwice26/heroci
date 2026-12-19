package migrate

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/clickTwice26/heroci/internal/config"
)

// strategy converts strategy.matrix: keys with lists of plain values,
// include and exclude. Values that are objects, and matrices computed by
// an expression, have no equivalent.
func (c *converter) strategy(where string, s *Strategy, job *config.Job) {
	if s == nil {
		return
	}
	where += " strategy"
	if s.FailFast != "" {
		c.add(Mapped, where+".fail-fast", "not kept", "heroci lets every combination finish", docMatrix)
	}
	if s.MaxParallel != "" {
		c.add(Mapped, where+".max-parallel", "not kept", "heroci runs as many combinations at once as it has workers", docMatrix)
	}
	m := &s.Matrix
	switch m.Kind {
	case 0:
		return
	case yaml.MappingNode:
	default:
		c.add(Manual, where+".matrix", "not converted", "heroci matrices are written out, not computed by an expression", docMatrix)
		return
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		key, values := m.Content[i].Value, m.Content[i+1]
		if key == "include" || key == "exclude" {
			if entries, ok := c.matrixEntries(where+".matrix."+key, values); ok {
				if key == "include" {
					job.Matrix.Include = entries
				} else {
					job.Matrix.Exclude = entries
				}
				c.add(Converted, where+".matrix."+key, fmt.Sprintf("%d entries", len(entries)), "", "")
			}
			continue
		}
		if list, ok := c.matrixValues(where+".matrix."+key, key, values); ok {
			if job.Matrix.Values == nil {
				job.Matrix.Values = map[string][]string{}
			}
			job.Matrix.Values[key] = list
			c.add(Converted, where+".matrix."+key, key+": "+strings.Join(list, ", "), "", "")
		}
	}
	c.checkExclude(where+".matrix.exclude", &job.Matrix)
}

// checkExclude drops exclude entries that name a key the matrix lost in
// the conversion: heroci refuses them, as GitHub does.
func (c *converter) checkExclude(where string, m *config.Matrix) {
	m.Exclude = slices.DeleteFunc(m.Exclude, func(entry map[string]string) bool {
		for key := range entry {
			if _, ok := m.Values[key]; !ok {
				c.add(Manual, where, "an entry left out", key+" is not one of the converted matrix keys", docMatrix)
				return true
			}
		}
		return false
	})
	if len(m.Exclude) == 0 {
		m.Exclude = nil
	}
}

// matrixValues reads one matrix key's values, or reports why it cannot.
func (c *converter) matrixValues(where, key string, values *yaml.Node) ([]string, bool) {
	if !labelName.MatchString(key) || values.Kind != yaml.SequenceNode || len(values.Content) == 0 {
		c.add(Manual, where, "not converted", "heroci matrix keys are plain names with a list of plain values", docMatrix)
		return nil, false
	}
	var list []string
	for _, v := range values.Content {
		if v.Kind != yaml.ScalarNode || strings.Contains(v.Value, "${{") {
			c.add(Manual, where, "not converted", "heroci matrix values are plain text, not objects or expressions", docMatrix)
			return nil, false
		}
		list = append(list, v.Value)
	}
	return list, true
}

// matrixEntries reads include or exclude: a list of objects with plain
// values.
func (c *converter) matrixEntries(where string, node *yaml.Node) ([]map[string]string, bool) {
	fail := func() ([]map[string]string, bool) {
		c.add(Manual, where, "not converted", "heroci reads a list of objects with plain values; the combinations it adds or removes are missing", docMatrix)
		return nil, false
	}
	if node.Kind != yaml.SequenceNode {
		return fail()
	}
	var entries []map[string]string
	for _, item := range node.Content {
		if item.Kind != yaml.MappingNode || len(item.Content) == 0 {
			return fail()
		}
		entry := map[string]string{}
		for i := 0; i+1 < len(item.Content); i += 2 {
			key, value := item.Content[i].Value, item.Content[i+1]
			if !labelName.MatchString(key) || value.Kind != yaml.ScalarNode || strings.Contains(value.Value, "${{") {
				return fail()
			}
			entry[key] = value.Value
		}
		entries = append(entries, entry)
	}
	return entries, true
}
