package expr

import (
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
)

var testEnv = Env{
	Vars: map[string]string{
		"branch":    "main",
		"event":     "push",
		"matrix.os": "linux",
		"empty":     "",
	},
	Funcs: map[string]func() bool{
		"success": func() bool { return true },
		"failure": func() bool { return false },
	},
}

func TestEval(t *testing.T) {
	tests := []struct {
		src  string
		want bool
	}{
		{"true", true},
		{"false", false},
		{"branch == 'main'", true},
		{"branch != 'main'", false},
		{"'main' == branch", true},
		{"matrix.os == 'linux' && event == 'push'", true},
		{"branch == 'dev' || event == 'push'", true},
		{"!(branch == 'dev')", true},
		{"!!true", true},
		{"success()", true},
		{"failure() || success()", true},
		{"branch", true},
		{"empty", false},
		{"true == 'true'", true},
		{"false || false || true", true},
		{"true && true && false", false},
		{"true || false && false", true}, // && binds tighter than ||
		{"  branch=='main'  ", true},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			e, err := Compile(tt.src)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			got, err := e.Eval(testEnv)
			if err != nil {
				t.Fatalf("Eval: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestShortCircuitSkipsUnknownNames(t *testing.T) {
	e, err := Compile("true || nope == 'x'")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.Eval(testEnv); err != nil || !got {
		t.Errorf("got %v, %v; want true, nil", got, err)
	}
}

func TestCompileErrors(t *testing.T) {
	for _, src := range []string{
		"", "branch ==", "(true", "true)", "'open", "branch = 'x'", "a b", "&& true", "x == y == z",
	} {
		t.Run(src, func(t *testing.T) {
			_, err := Compile(src)
			if code, _ := errcode.Of(err); code != errcode.ExpressionSyntax {
				t.Errorf("code = %q, want %s (error: %v)", code, errcode.ExpressionSyntax, err)
			}
		})
	}
}

func TestEvalErrors(t *testing.T) {
	for _, src := range []string{"nope == 'x'", "always()"} {
		t.Run(src, func(t *testing.T) {
			e, err := Compile(src)
			if err != nil {
				t.Fatal(err)
			}
			_, err = e.Eval(testEnv)
			if code, _ := errcode.Of(err); code != errcode.ExpressionEval {
				t.Errorf("code = %q, want %s (error: %v)", code, errcode.ExpressionEval, err)
			}
		})
	}
}

func FuzzCompile(f *testing.F) {
	for _, seed := range []string{"branch == 'main'", "!(a || b) && c()", "'x' != y", "(((", "!"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		e, err := Compile(src)
		if err != nil {
			return
		}
		_, _ = e.Eval(testEnv) // must never panic
	})
}

func TestOptionalNames(t *testing.T) {
	env := Env{Vars: map[string]string{"needs.a.outputs.x": "1"}, Optional: []string{"needs.a.outputs."}}
	for src, want := range map[string]bool{
		"needs.a.outputs.x == '1'":      true,
		"needs.a.outputs.missing == ''": true,
	} {
		e, err := Compile(src)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := e.Eval(env); err != nil || got != want {
			t.Errorf("%s = %v, %v", src, got, err)
		}
	}
	// Other names, and the prefix alone, are still checked.
	for _, src := range []string{"needs.b.outputs.x == ''", "needs.a.outputs. == ''"} {
		if e, err := Compile(src); err == nil {
			if _, err := e.Eval(env); err == nil {
				t.Errorf("%s: no error", src)
			}
		}
	}
}
