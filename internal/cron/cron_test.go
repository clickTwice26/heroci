package cron

import (
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestMatches(t *testing.T) {
	cases := []struct {
		expr string
		when string
		want bool
	}{
		{"0 3 * * *", "2026-12-16 03:00", true},
		{"0 3 * * *", "2026-12-16 03:01", false},
		{"*/15 * * * *", "2026-12-16 10:45", true},
		{"*/15 * * * *", "2026-12-16 10:46", false},
		{"0 9-17/4 * * *", "2026-12-16 13:00", true},
		{"0 9-17/4 * * *", "2026-12-16 15:00", false},
		{"0 0 * * 0", "2026-12-20 00:00", true}, // a Sunday
		{"0 0 * * 7", "2026-12-20 00:00", true},
		{"0 0 * * 1-5", "2026-12-20 00:00", false},
		{"0 0 1 * 1", "2026-12-01 00:00", true}, // the 1st, a Tuesday: either day field matches
		{"0 0 1 * 1", "2026-12-14 00:00", true}, // a Monday
		{"0 0 1 * 1", "2026-12-15 00:00", false},
		{"30 2 * 6 *", "2026-12-16 02:30", false},
		{"@daily", "2026-12-16 00:00", true},
		{"@hourly", "2026-12-16 07:00", true},
		{"5,35 * * * *", "2026-12-16 07:35", true},
	}
	for _, c := range cases {
		s, err := Parse(c.expr)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.expr, err)
		}
		if got := s.Matches(at(c.when)); got != c.want {
			t.Errorf("%q at %s = %v, want %v", c.expr, c.when, got, c.want)
		}
	}
}

func TestParseRejects(t *testing.T) {
	for _, bad := range []string{"", "* * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "* * * * 8", "*/0 * * * *", "5-1 * * * *", "a * * * *", "@sometimes"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) = nil error", bad)
		}
	}
}

func TestFiredBetween(t *testing.T) {
	s, _ := Parse("0 3 * * *")
	got, ok := s.FiredBetween(at("2026-12-15 12:00"), at("2026-12-16 12:00"))
	if !ok || !got.Equal(at("2026-12-16 03:00")) {
		t.Errorf("FiredBetween = %v, %v", got, ok)
	}
	if _, ok := s.FiredBetween(at("2026-12-16 03:00"), at("2026-12-16 12:00")); ok {
		t.Error("the start is excluded: 03:00 already fired")
	}
	// After a month offline, it looks back a week only, and still finds one.
	if _, ok := s.FiredBetween(at("2026-11-01 00:00"), at("2026-12-16 12:00")); !ok {
		t.Error("expected a time within the last week")
	}
}
