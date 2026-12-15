package errcode

import (
	"errors"
	"fmt"
	"regexp"
	"testing"
)

func TestTableIsWellFormed(t *testing.T) {
	format := regexp.MustCompile(`^HERO-E\d{4}$`)
	seen := map[Code]bool{}
	var previous Code

	for _, info := range All() {
		if !format.MatchString(string(info.Code)) {
			t.Errorf("%q does not match HERO-Exxxx", info.Code)
		}
		if seen[info.Code] {
			t.Errorf("%s is listed twice", info.Code)
		}
		if info.Title == "" || info.Help == "" {
			t.Errorf("%s needs a title and a help text", info.Code)
		}
		if info.Code <= previous {
			t.Errorf("%s is out of order; keep the table sorted", info.Code)
		}
		seen[info.Code] = true
		previous = info.Code
	}
}

func TestLookup(t *testing.T) {
	info, ok := Lookup(ConfigInvalid)
	if !ok || info.Code != ConfigInvalid {
		t.Fatalf("Lookup(%s) = %v, %v", ConfigInvalid, info, ok)
	}
	if _, ok := Lookup("HERO-E9999"); ok {
		t.Fatal("Lookup of an unknown code should fail")
	}
}

func TestErrorMessageAndCode(t *testing.T) {
	cause := errors.New("disk full")
	err := fmt.Errorf("saving: %w", Wrap(StepFailed, cause, "step %q", "build"))

	if got, want := err.Error(), `saving: step "build": disk full`; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if code, ok := Of(err); !ok || code != StepFailed {
		t.Errorf("Of() = %q, %v; want %q", code, ok, StepFailed)
	}
	if !errors.Is(err, cause) {
		t.Error("the cause should be reachable with errors.Is")
	}
	if _, ok := Of(errors.New("plain")); ok {
		t.Error("a plain error has no code")
	}
}
