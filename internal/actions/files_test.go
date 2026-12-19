package actions

import (
	"strings"
	"testing"
)

func TestParseFile(t *testing.T) {
	any := func(string) bool { return true }
	got, err := ParseFile("$GITHUB_ENV", []byte("A=1\nB<<EOF\nx\ny=z\nEOF\nA=2\n"), any)
	if err != nil || len(got) != 2 || got["A"] != "2" || got["B"] != "x\ny=z" {
		t.Errorf("ParseFile = %q, %v", got, err)
	}
	if _, err := ParseFile("$GITHUB_ENV", []byte("B<<EOF\nx\n"), any); err == nil || !strings.Contains(err.Error(), "$GITHUB_ENV line 2") {
		t.Errorf("unclosed: %v", err)
	}
	if _, err := ParseFile("$X", []byte("a b=1\n"), func(n string) bool { return !strings.Contains(n, " ") }); err == nil {
		t.Error("an invalid name was accepted")
	}
}
