package actions

import "testing"

func TestParseRef(t *testing.T) {
	good := map[string]Ref{
		"actions/setup-node@v4":                           {Owner: "actions", Repo: "setup-node", Version: "v4"},
		"github/codeql-action/init@v3.1":                  {Owner: "github", Repo: "codeql-action", Path: "init", Version: "v3.1"},
		"acme/x@0123456789abcdef0123456789abcdef01234567": {Owner: "acme", Repo: "x", Version: "0123456789abcdef0123456789abcdef01234567"},
		"acme/x@release/v1":                               {Owner: "acme", Repo: "x", Version: "release/v1"},
		"./.github/actions/build":                         {Local: ".github/actions/build"},
		"docker://alpine:3.20":                            {Image: "alpine:3.20"},
	}
	for uses, want := range good {
		got, err := ParseRef(uses)
		if err != nil || got != want {
			t.Errorf("%s = %+v, %v", uses, got, err)
		}
		if got.String() != uses && got.Local == "" {
			t.Errorf("%s: String = %s", uses, got.String())
		}
	}
	for _, bad := range []string{"actions/setup-node", "setup-node@v4", "acme/x@", "acme/x@-v", "acme/x@a..b",
		"acme/../x@v1", "./", "./../x", "docker://", "docker://-x", "acme/x y@v1"} {
		if r, err := ParseRef(bad); err == nil {
			t.Errorf("%s = %+v, want an error", bad, r)
		}
	}
}
