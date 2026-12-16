package pipeline

import (
	"maps"
	"testing"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/errcode"
)

func inputsFile() *config.File {
	return &config.File{On: config.Triggers{Manual: &config.Manual{Inputs: map[string]*config.Input{
		"level":  {Default: "quick", Options: []string{"quick", "full"}},
		"target": {Required: true},
		"note":   nil,
	}}}}
}

func TestResolveInputs(t *testing.T) {
	got, err := ResolveInputs(inputsFile(), EventManual, map[string]string{"target": "eu", "level": "full"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"level": "full", "target": "eu", "note": ""}
	if !maps.Equal(got, want) {
		t.Errorf("inputs = %v, want %v", got, want)
	}

	got, err = ResolveInputs(inputsFile(), EventPush, nil)
	if err != nil || got["level"] != "quick" {
		t.Errorf("push gets defaults: %v, %v", got, err)
	}
}

func TestResolveInputsRejects(t *testing.T) {
	for name, given := range map[string]map[string]string{
		"unknown":     {"target": "eu", "colour": "red"},
		"not option":  {"target": "eu", "level": "huge"},
		"missing req": {},
	} {
		_, err := ResolveInputs(inputsFile(), EventManual, given)
		if code, _ := errcode.Of(err); code != errcode.InputInvalid {
			t.Errorf("%s: error %v, want %s", name, err, errcode.InputInvalid)
		}
	}
	if _, err := ResolveInputs(inputsFile(), EventPush, map[string]string{"level": "full"}); err == nil {
		t.Error("a push must not take inputs")
	}
}

func TestParseInputs(t *testing.T) {
	got, err := ParseInputs([]string{"a=1", "b=x=y", "c="})
	if err != nil || got["b"] != "x=y" || got["c"] != "" {
		t.Errorf("ParseInputs = %v, %v", got, err)
	}
	for _, bad := range [][]string{{"novalue"}, {"=x"}, {"a=1", "a=2"}} {
		if _, err := ParseInputs(bad); err == nil {
			t.Errorf("ParseInputs(%v) = nil error", bad)
		}
	}
}
