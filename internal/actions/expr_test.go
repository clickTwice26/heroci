package actions

import (
	"fmt"
	"strings"
	"testing"
)

func testContexts() Contexts {
	return Contexts{
		"inputs": map[string]any{"name": "World", "token": "", "count": "3", "flag": "true"},
		"env":    map[string]any{"HOME": "/root"},
		"github": map[string]any{"ref": "refs/heads/main", "event_name": "push", "token": "tok"},
		"steps":  map[string]any{"say": map[string]any{"outputs": map[string]any{"text": "hi"}}},
		"runner": map[string]any{"os": "Linux"},
		"list":   []any{"a", "b", float64(2)},
	}
}

func TestEval(t *testing.T) {
	for src, want := range map[string]any{
		"inputs.name":                           "World",
		"inputs.NAME":                           "World",
		"inputs['name']":                        "World",
		"inputs.missing":                        nil,
		"steps.say.outputs.text":                "hi",
		"inputs.token || github.token":          "tok",
		"inputs.name && 'yes'":                  "yes",
		"inputs.token && 'yes'":                 "",
		"github.ref == 'REFS/HEADS/MAIN'":       true,
		"github.event_name != 'push'":           false,
		"inputs.count == 3":                     true,
		"inputs.count > 2 && inputs.count < 4":  true,
		"!inputs.token":                         true,
		"(1 == 1) && !(2 == 3)":                 true,
		"contains('Hello World', 'world')":      true,
		"contains(list, 'b')":                   true,
		"contains(list, 2)":                     true,
		"startsWith(github.ref, 'refs/heads/')": true,
		"endsWith(github.ref, '/dev')":          false,
		"format('{0}-{1}', inputs.name, 7)":     "World-7",
		"format('{{0}} {0}', 'x')":              "{0} x",
		"join(list, '+')":                       "a+b+2",
		"fromJSON('{\"a\":[1,2]}').a[1]":        float64(2),
		"fromJSON(inputs.flag)":                 true,
		"'it''s'":                               "it's",
		"null":                                  nil,
		"list[0]":                               "a",
		"list[9]":                               nil,
		"runner.os == 'linux'":                  true,
		"'abc' == 1":                            false,
		"'abc' != 1":                            true,
		"success()":                             true,
	} {
		got, err := Eval(src, testContexts(), Funcs{"success": func([]any) (any, error) { return true, nil }})
		if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s = %#v, %v; want %#v", src, got, err, want)
		}
	}
	for src, msg := range map[string]string{
		"secrets.TOKEN":      `unknown context "secrets"`,
		"inputs.":            "expected a name",
		"inputs.*.x":         "not supported",
		"hashFiles('x')":     "hashFiles() is not supported",
		"(1 == 1":            `expected ")"`,
		"1 == 1)":            `unexpected ")"`,
		"inputs.name ~ 'x'":  "cannot read",
		"contains('a')":      "needs 2 arguments",
		"":                   "unexpected end",
		"format('{1}', 'x')": "no argument {1}",
		"format('{0', 'x')":  "unclosed",
	} {
		if _, err := Eval(src, testContexts(), nil); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%q: err = %v, want %q", src, err, msg)
		}
	}
}

func TestInterpolate(t *testing.T) {
	got, err := Interpolate("Hello ${{ inputs.name }}, ${{ steps.say.outputs.text }}! ${{ 1 == 1 }}", testContexts(), nil)
	if err != nil || got != "Hello World, hi! true" {
		t.Errorf("Interpolate = %q, %v", got, err)
	}
	if got, err := Interpolate("no expressions", nil, nil); err != nil || got != "no expressions" {
		t.Errorf("plain = %q, %v", got, err)
	}
	if _, err := Interpolate("${{ secrets.X }}", testContexts(), nil); err == nil || !strings.Contains(err.Error(), "${{ secrets.X }}") {
		t.Errorf("err = %v", err)
	}
}

func TestCondition(t *testing.T) {
	funcs := Funcs{
		"success": func([]any) (any, error) { return false, nil },
		"always":  func([]any) (any, error) { return true, nil },
	}
	for cond, want := range map[string]bool{
		"":                             false, // success()
		"always()":                     true,
		"${{ inputs.flag == 'true' }}": true,
		"inputs.token":                 false,
	} {
		got, err := Condition(cond, testContexts(), funcs)
		if err != nil || got != want {
			t.Errorf("%q = %v, %v", cond, got, err)
		}
	}
}

func FuzzEval(f *testing.F) {
	for _, seed := range []string{"inputs.name || github.token", "format('{0}', fromJSON('[1]')[0])", "!(a == 'b') && contains(list, 2)", "x['y'].z[0]", "'it''s'"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		_, _ = Eval(src, testContexts(), nil)
		_, _ = Interpolate("a ${{ "+src+" }} b", testContexts(), nil)
	})
}
