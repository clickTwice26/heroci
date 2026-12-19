package schema

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/server"
)

// node is a JSON Schema object, as far as these tests need it.
type node = map[string]any

func load(t *testing.T, name string) node {
	t.Helper()
	data, _ := Get(name)
	var n node
	if err := json.Unmarshal(data, &n); err != nil {
		t.Fatalf("%s.schema.json is not JSON: %v", name, err)
	}
	return n
}

// TestSchemasMatchStructs walks each schema next to the Go type it
// describes: every yaml key must be in the schema, and every schema key
// must be a yaml key.
func TestSchemasMatchStructs(t *testing.T) {
	for name, typ := range map[string]reflect.Type{
		"hero":   reflect.TypeFor[config.File](),
		"server": reflect.TypeFor[server.Config](),
	} {
		root := load(t, name)
		compare(t, root, root, typ, name)
	}
}

func compare(t *testing.T, root, n node, typ reflect.Type, path string) {
	t.Helper()
	n = resolve(t, root, n)
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	switch typ.Kind() {
	case reflect.Struct:
		props, _ := n["properties"].(node)
		if props == nil { // a short form and an object form: check the object
			for _, v := range asList(n["oneOf"]) {
				if p, ok := v["properties"].(node); ok {
					props = p
				}
			}
		}
		fields := yamlFields(typ)
		if len(fields) == 0 && reflect.PointerTo(typ).Implements(reflect.TypeFor[yaml.Unmarshaler]()) {
			return // read by hand, such as config.Matrix: its own tests check it
		}
		if got, want := slices.Sorted(maps.Keys(props)), slices.Sorted(maps.Keys(fields)); !slices.Equal(got, want) {
			t.Errorf("%s: schema has %v, Go has %v", path, got, want)
		}
		for key, ft := range fields {
			if p, ok := props[key].(node); ok {
				compare(t, root, p, ft, path+"."+key)
			}
		}
	case reflect.Map:
		if extra, ok := n["additionalProperties"].(node); ok {
			compare(t, root, extra, typ.Elem(), path+".*")
		} else if isStructLike(typ.Elem()) {
			t.Errorf("%s: map of objects without additionalProperties", path)
		}
	case reflect.Slice:
		if items, ok := n["items"].(node); ok {
			compare(t, root, items, typ.Elem(), path+"[]")
		}
	}
}

// asList returns the objects of a JSON array such as oneOf.
func asList(v any) []node {
	items, _ := v.([]any)
	var list []node
	for _, item := range items {
		if n, ok := item.(node); ok {
			list = append(list, n)
		}
	}
	return list
}

func resolve(t *testing.T, root, n node) node {
	ref, ok := n["$ref"].(string)
	if !ok {
		return n
	}
	name, found := strings.CutPrefix(ref, "#/$defs/")
	def, _ := root["$defs"].(node)[name].(node)
	if !found || def == nil {
		t.Fatalf("unresolvable $ref %s", ref)
	}
	return def
}

func yamlFields(typ reflect.Type) map[string]reflect.Type {
	fields := map[string]reflect.Type{}
	for f := range typ.Fields() {
		if key, _, _ := strings.Cut(f.Tag.Get("yaml"), ","); key != "" && key != "-" && f.IsExported() {
			fields[key] = f.Type
		}
	}
	return fields
}

func isStructLike(typ reflect.Type) bool {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	return typ.Kind() == reflect.Struct
}

func TestGet(t *testing.T) {
	for _, name := range Names {
		if data, ok := Get(name); !ok || !json.Valid(data) {
			t.Errorf("%s: %v", name, ok)
		}
	}
	if _, ok := Get("nope"); ok {
		t.Error("unknown schema found")
	}
}
