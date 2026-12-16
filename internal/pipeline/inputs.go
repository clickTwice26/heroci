package pipeline

import (
	"maps"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/errcode"
)

// ResolveInputs checks the inputs given to a run against hero.yml's
// `on.manual.inputs`, and fills in defaults. Only manual runs take inputs;
// other events get just the defaults.
func ResolveInputs(f *config.File, event string, given map[string]string) (map[string]string, error) {
	declared := map[string]*config.Input{}
	if f.On.Manual != nil {
		declared = f.On.Manual.Inputs
	}
	if event != EventManual && len(given) > 0 {
		return nil, errcode.New(errcode.InputInvalid, "only manual runs take inputs")
	}

	resolved := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		in, ok := declared[name]
		if !ok {
			return nil, errcode.New(errcode.InputInvalid, "unknown input %q (hero.yml declares: %s)", name, inputNames(declared))
		}
		value := given[name]
		if in != nil && len(in.Options) > 0 && !slices.Contains(in.Options, value) {
			return nil, errcode.New(errcode.InputInvalid, "input %s=%q is not one of %v", name, value, in.Options)
		}
		resolved[name] = value
	}
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		in := declared[name]
		if _, ok := resolved[name]; ok {
			continue
		}
		switch {
		case in == nil:
			resolved[name] = ""
		case in.Required && event == EventManual:
			return nil, errcode.New(errcode.InputInvalid, "input %q is required: pass --input %s=<value>", name, name)
		default:
			resolved[name] = in.Default
		}
	}
	return resolved, nil
}

func inputNames(declared map[string]*config.Input) string {
	if len(declared) == 0 {
		return "none"
	}
	return strings.Join(slices.Sorted(maps.Keys(declared)), ", ")
}

// InputEnvName is the environment variable an input is given to steps as:
// "level" becomes "HERO_INPUT_LEVEL".
func InputEnvName(name string) string {
	return "HERO_INPUT_" + strings.ToUpper(name)
}

// ParseInputs reads name=value pairs, as given to --input.
func ParseInputs(pairs []string) (map[string]string, error) {
	inputs := map[string]string{}
	for _, pair := range pairs {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || name == "" {
			return nil, errcode.New(errcode.Usage, "--input %q: write it as name=value", pair)
		}
		if _, dup := inputs[name]; dup {
			return nil, errcode.New(errcode.Usage, "--input %s is given twice", name)
		}
		inputs[name] = value
	}
	return inputs, nil
}
