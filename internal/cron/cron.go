package cron

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Schedule is a parsed cron expression.
type Schedule struct {
	minute, hour, dom, month, dow uint64 // bit i set: value i matches
	domAny, dowAny                bool   // the field was "*"
}

var shortcuts = map[string]string{
	"@hourly":   "0 * * * *",
	"@daily":    "0 0 * * *",
	"@midnight": "0 0 * * *",
	"@weekly":   "0 0 * * 0",
	"@monthly":  "0 0 1 * *",
	"@yearly":   "0 0 1 1 *",
	"@annually": "0 0 1 1 *",
}

// field is the valid range of one of the five fields.
type field struct {
	name     string
	min, max int
}

var fields = [5]field{
	{"minute", 0, 59}, {"hour", 0, 23}, {"day of month", 1, 31}, {"month", 1, 12}, {"day of week", 0, 7},
}

// Parse reads a cron expression.
func Parse(expr string) (*Schedule, error) {
	expr = strings.TrimSpace(expr)
	if full, ok := shortcuts[expr]; ok {
		expr = full
	}
	parts := strings.Fields(expr)
	if len(parts) != 5 {
		return nil, fmt.Errorf("%q: a schedule has 5 fields (minute hour day month weekday), e.g. \"0 3 * * *\"", expr)
	}
	var bits [5]uint64
	for i, part := range parts {
		b, err := parseField(part, fields[i])
		if err != nil {
			return nil, fmt.Errorf("%q: %w", expr, err)
		}
		bits[i] = b
	}
	if bits[4]&(1<<7) != 0 { // 7 is Sunday too
		bits[4] |= 1
	}
	return &Schedule{
		minute: bits[0], hour: bits[1], dom: bits[2], month: bits[3], dow: bits[4],
		domAny: parts[2] == "*", dowAny: parts[4] == "*",
	}, nil
}

func parseField(text string, f field) (uint64, error) {
	var bits uint64
	for item := range strings.SplitSeq(text, ",") {
		rangePart, stepText, hasStep := strings.Cut(item, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepText)
			if err != nil || n < 1 {
				return 0, fmt.Errorf("%s: bad step %q", f.name, stepText)
			}
			step = n
		}
		lo, hi := f.min, f.max
		if rangePart != "*" {
			loText, hiText, isRange := strings.Cut(rangePart, "-")
			var err error
			if lo, err = number(loText, f); err != nil {
				return 0, err
			}
			hi = lo
			if isRange {
				if hi, err = number(hiText, f); err != nil {
					return 0, err
				}
			} else if hasStep {
				hi = f.max // "5/10" means 5, 15, 25, ...
			}
			if lo > hi {
				return 0, fmt.Errorf("%s: range %s goes backwards", f.name, rangePart)
			}
		}
		for v := lo; v <= hi; v += step {
			bits |= 1 << v
		}
	}
	return bits, nil
}

func number(text string, f field) (int, error) {
	n, err := strconv.Atoi(text)
	if err != nil || n < f.min || n > f.max {
		return 0, fmt.Errorf("%s: %q is not a number from %d to %d", f.name, text, f.min, f.max)
	}
	return n, nil
}

// Matches reports whether the schedule fires in the minute of t (UTC).
func (s *Schedule) Matches(t time.Time) bool {
	t = t.UTC()
	if s.minute&(1<<t.Minute()) == 0 || s.hour&(1<<t.Hour()) == 0 || s.month&(1<<int(t.Month())) == 0 {
		return false
	}
	domOK := s.dom&(1<<t.Day()) != 0
	dowOK := s.dow&(1<<int(t.Weekday())) != 0
	if s.domAny || s.dowAny {
		return domOK && dowOK
	}
	return domOK || dowOK
}

// FiredBetween returns the last time in (after, until] the schedule fires,
// to the minute, and whether there is one. It looks at most a week back
// from until, so a long outage costs one check per minute of a week at
// most.
func (s *Schedule) FiredBetween(after, until time.Time) (time.Time, bool) {
	t := until.UTC().Truncate(time.Minute)
	stop := after.UTC()
	if limit := until.Add(-7 * 24 * time.Hour); stop.Before(limit) {
		stop = limit
	}
	for ; t.After(stop); t = t.Add(-time.Minute) {
		if s.Matches(t) {
			return t, true
		}
	}
	return time.Time{}, false
}
