package handbook

import (
	"strings"
	"testing"
)

func TestLLMsTxt(t *testing.T) {
	b := testBook(t)
	txt := b.LLMsTxt("http://127.0.0.1:7777/", "v0.1.0")
	for _, want := range []string{"# heroci v0.1.0", "- [Deploys](http://127.0.0.1:7777/docs/deploy.md)", "/llms-full.txt"} {
		if !strings.Contains(txt, want) {
			t.Errorf("llms.txt lacks %q:\n%s", want, txt)
		}
	}
	full := b.LLMsFullTxt("v0.1.0")
	if !strings.Contains(full, "<!-- page: server -->") || !strings.Contains(full, "## Health checks") {
		t.Errorf("llms-full.txt:\n%s", full)
	}
}
