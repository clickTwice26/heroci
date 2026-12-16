package github

import (
	"fmt"
	"strings"
	"testing"
)

func TestAnnotations(t *testing.T) {
	log := strings.Join([]string{
		"hero | run 4, attempt 1",
		"test | ./internal/store/runs.go:42:7: undefined: foo",
		"test | ./internal/store/runs.go:42:7: undefined: foo", // printed twice: one annotation
		"lint | /srv/work/4/cmd/app/main.go:3: warning: unused import",
		"test | at 12:30:01 the server said hi",
		"test | see https://example.com:443/x for details",
		"test | ../outside.go:1: not in the repository",
		"build | src/app.ts:10:5 - error TS2304: Cannot find name 'x'.",
		"rust |   --> src/main.rs:4:9",
		"no prefix here.go:1: ignored",
	}, "\n")
	got := Annotations(strings.NewReader(log), "/srv/work/4")
	want := []string{
		"internal/store/runs.go:42 failure undefined: foo",
		"cmd/app/main.go:3 warning warning: unused import",
		"src/app.ts:10 failure - error TS2304: Cannot find name 'x'.",
	}
	var lines []string
	for _, a := range got {
		lines = append(lines, fmt.Sprintf("%s:%d %s %s", a.Path, a.StartLine, a.Level, a.Message))
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("annotations:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestAnnotationsLimit(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 80; i++ {
		fmt.Fprintf(&b, "test | a.go:%d: bad\n", i)
	}
	if got := Annotations(strings.NewReader(b.String()), ""); len(got) != MaxAnnotations || got[0].StartLine != 1 {
		t.Errorf("%d annotations, first %+v", len(got), got[0])
	}
}
