package migrate

import (
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/clickTwice26/heroci/internal/config"
)

// strategy converts strategy.matrix. heroci matrices are keys with lists
// of values; include, exclude and values that are objects have no
// equivalent yet.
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
		if list, ok := c.matrixValues(where+".matrix."+key, key, values); ok {
			if job.Matrix.Values == nil {
				job.Matrix.Values = map[string][]string{}
			}
			job.Matrix.Values[key] = list
			c.add(Converted, where+".matrix."+key, key+": "+strings.Join(list, ", "), "", "")
		}
	}
}

// matrixValues reads one matrix key's values, or reports why it cannot.
func (c *converter) matrixValues(where, key string, values *yaml.Node) ([]string, bool) {
	if key == "include" || key == "exclude" {
		c.add(Manual, where, "not converted", "heroci matrices have no include or exclude yet; the combinations they add or remove are missing", docMatrix)
		return nil, false
	}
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
