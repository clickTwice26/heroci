package runner

import (
	"maps"
	"os"
	"strings"
	"testing"
)

func TestParseOutputs(t *testing.T) {
	got, err := parseOutputs([]byte("version=1.2.3\r\nempty=\n\nurl=http://x/?a=b\nnotes<<EOF\nline one\nkey=not an output\nEOF\nversion=1.2.4\n"))
	want := map[string]string{"version": "1.2.4", "empty": "", "url": "http://x/?a=b", "notes": "line one\nkey=not an output"}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("parseOutputs = %q, %v", got, err)
	}
	for data, msg := range map[string]string{
		"just text\n":        "write name=value",
		"x<<EOF\nnever ends": "no closing line",
		"bad name=1\n":       "is not a valid name (letters",
		"=1\n":               "is not a valid name (letters",
	} {
		if _, err := parseOutputs([]byte(data)); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%q: err = %v, want %q", data, err, msg)
		}
	}
}

func TestOutputFile(t *testing.T) {
	o, err := newOutputFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.path, []byte("a=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := o.read(); err != nil || got["a"] != "1" {
		t.Errorf("read = %v, %v", got, err)
	}
	if _, err := o.read(); err == nil {
		t.Error("the file is still there after read")
	}
}
