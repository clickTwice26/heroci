package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestSchemaCommand(t *testing.T) {
	for args, title := range map[string]string{"": "hero.yml", "hero": "hero.yml", "server.yml": "server.yml"} {
		var out bytes.Buffer
		app := &App{Stdout: &out, Stderr: &out}
		code := app.Run(context.Background(), append([]string{"schema"}, strings.Fields(args)...))
		var s struct{ Title string }
		if err := json.Unmarshal(out.Bytes(), &s); code != 0 || err != nil || s.Title != title {
			t.Errorf("schema %s: exit %d, title %q, %v", args, code, s.Title, err)
		}
	}
	var out bytes.Buffer
	if code := (&App{Stdout: &out, Stderr: &out}).Run(context.Background(), []string{"schema", "nope"}); code != ExitUsage {
		t.Errorf("unknown schema: exit %d", code)
	}
}
