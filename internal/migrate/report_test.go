package migrate

import (
	"strings"
	"testing"
)

func TestReportWriteTextPutsManualWorkFirst(t *testing.T) {
	r := Report{Items: []Item{
		{Kind: Converted, Where: "ci.yml on.push", What: "branches main"},
		{Kind: Mapped, Where: "ci.yml jobs.a runs-on", What: "runs_on: [linux]", Why: "labels", Doc: docRunners},
		{Kind: Manual, Where: "ci.yml jobs.a outputs", What: "not converted", Why: "no outputs", Doc: docOutputs},
	}}
	if r.Count(Manual) != 1 || r.Count(Converted) != 1 {
		t.Errorf("counts: %d manual, %d converted", r.Count(Manual), r.Count(Converted))
	}
	var b strings.Builder
	if err := r.WriteText(&b); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	manual, mapped, converted := strings.Index(out, "Needs your attention (1)"), strings.Index(out, "Mapped"), strings.Index(out, "Converted one to one")
	if manual < 0 || manual > mapped || mapped > converted {
		t.Errorf("sections out of order:\n%s", out)
	}
	if !strings.Contains(out, "see "+docOutputs) || !strings.Contains(out, "      no outputs\n") {
		t.Errorf("item lacks its reason or link:\n%s", out)
	}
}

func TestReportWriteTextSkipsEmptySections(t *testing.T) {
	r := Report{Items: []Item{{Kind: Converted, Where: "x", What: "y"}}}
	var b strings.Builder
	_ = r.WriteText(&b)
	if strings.Contains(b.String(), "attention") || strings.Contains(b.String(), "Mapped") {
		t.Errorf("empty sections printed:\n%s", b.String())
	}
}
