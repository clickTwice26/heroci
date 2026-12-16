package secrets

import (
	"cmp"
	"encoding/base64"
	"net/url"
	"slices"
	"strings"
)

// minMasked is the shortest value masked. Masking shorter values would
// hide every "1" or "on" in a log, and such values are not secret anyway.
const minMasked = 4

// Masker hides secret values in log lines.
type Masker struct {
	replacer *strings.Replacer
}

// NewMasker returns a Masker for values. Each value is hidden as written
// and in the forms a build commonly prints it: base64 (standard and URL,
// with and without padding) and URL-escaped. A value of several lines is
// hidden line by line, because logs are written a line at a time.
func NewMasker(values []string) *Masker {
	var forms []string
	for _, v := range values {
		for line := range strings.SplitSeq(v, "\n") {
			forms = append(forms, encodings(strings.TrimSuffix(line, "\r"))...)
		}
	}
	forms = slices.DeleteFunc(forms, func(f string) bool { return len(f) < minMasked })
	// Longest first, so a value containing another is hidden whole.
	slices.SortFunc(forms, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	forms = slices.Compact(forms)
	if len(forms) == 0 {
		return &Masker{}
	}
	pairs := make([]string, 0, 2*len(forms))
	for _, f := range forms {
		pairs = append(pairs, f, "***")
	}
	return &Masker{replacer: strings.NewReplacer(pairs...)}
}

func encodings(v string) []string {
	b := []byte(v)
	return []string{
		v,
		base64.StdEncoding.EncodeToString(b),
		base64.RawStdEncoding.EncodeToString(b),
		base64.URLEncoding.EncodeToString(b),
		base64.RawURLEncoding.EncodeToString(b),
		url.QueryEscape(v),
		url.PathEscape(v),
	}
}

// Mask returns line with every secret replaced by ***. A nil Masker masks
// nothing.
func (m *Masker) Mask(line string) string {
	if m == nil || m.replacer == nil {
		return line
	}
	return m.replacer.Replace(line)
}
