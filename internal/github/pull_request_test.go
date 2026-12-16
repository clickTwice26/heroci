package github

import "testing"

func TestParsePullRequest(t *testing.T) {
	body := `{"action":"synchronize","number":7,
		"pull_request":{"head":{"ref":"feature","sha":"abc","repo":{"full_name":"acme/app"}},"base":{"ref":"main"}},
		"repository":{"full_name":"acme/app"}}`
	p, err := ParsePullRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if !p.NewCode() || p.FromFork() || p.Number != 7 || p.PR.Head.Ref != "feature" || p.PR.Base.Ref != "main" {
		t.Errorf("parsed = %+v", p)
	}

	fork := `{"action":"opened","number":8,
		"pull_request":{"head":{"ref":"main","sha":"def","repo":{"full_name":"stranger/app"}},"base":{"ref":"main"}},
		"repository":{"full_name":"acme/app"}}`
	if p, _ := ParsePullRequest([]byte(fork)); !p.FromFork() {
		t.Error("fork not detected")
	}
	deletedFork := `{"action":"opened","number":9,"pull_request":{"head":{"ref":"x","sha":"d","repo":null},"base":{"ref":"main"}},"repository":{"full_name":"acme/app"}}`
	if p, _ := ParsePullRequest([]byte(deletedFork)); !p.FromFork() {
		t.Error("deleted fork not treated as a fork")
	}
	closed := `{"action":"closed","number":7,"pull_request":{"head":{"sha":"a"},"base":{"ref":"main"}},"repository":{"full_name":"acme/app"}}`
	if p, _ := ParsePullRequest([]byte(closed)); p.NewCode() {
		t.Error("closed counted as new code")
	}
	if _, err := ParsePullRequest([]byte(`{"action":"opened"}`)); err == nil {
		t.Error("empty event accepted")
	}
}
