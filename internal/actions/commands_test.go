package actions

import (
	"strings"
	"testing"
)

func TestCommandWriter(t *testing.T) {
	var out strings.Builder
	var masked []string
	w := newCommandWriter(&out, func(v string) { masked = append(masked, v) })
	input := strings.Join([]string{
		"plain line",
		"::add-mask::s3cret",
		"::set-output name=version::1.2%0A3",
		"::save-state name=pid::42",
		"::group::Install",
		"::endgroup::",
		"::debug::hidden",
		"::error file=a.go,line=3::bad thing",
		"::warning::careful",
		"::stop-commands::tok",
		"::add-mask::not-a-command-now",
		"::tok::",
		"::set-env name=A::1",
		"::unknown::kept",
		"::not a command",
		"last",
	}, "\r\n")
	for _, chunk := range []string{input[:7], input[7:50], input[50:]} { // split mid-line
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"plain line",
		"▸ Install",
		"error a.go:3: bad thing",
		"warning: careful",
		"::add-mask::not-a-command-now",
		"! ::set-env:: is disabled, as on GitHub; write to $GITHUB_ENV or $GITHUB_PATH",
		"::unknown::kept",
		"::not a command",
		"last",
	}, "\n") + "\n"
	if out.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", out.String(), want)
	}
	if len(masked) != 1 || masked[0] != "s3cret" || w.outputs["version"] != "1.2\n3" || w.state["pid"] != "42" {
		t.Errorf("masked %q, outputs %q, state %q", masked, w.outputs, w.state)
	}
}
