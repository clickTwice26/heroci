package github

import (
	"bufio"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// problemLine matches the "file:line: message" and "file:line:col: message"
// lines that go, gcc, rustc (after "-->"), eslint --format unix, tsc and
// most other tools print. The file must look like a relative path with an
// extension, which keeps out URLs and times such as "12:30:01".
var problemLine = regexp.MustCompile(`^\s*(?:-->\s*)?([\w.\-/]+\.\w+):(\d+)(?::\d+)?:?\s*(.*)$`)

// Annotations finds problems worth marking in a run's log, in the format
// heroci writes ("<job> | <line>"). Paths are made relative to the
// repository root by removing prefix (the checkout directory), if given.
// At most MaxAnnotations are returned, the first ones in the log.
func Annotations(log io.Reader, prefix string) []Annotation {
	var found []Annotation
	seen := map[string]bool{}
	scanner := bufio.NewScanner(log)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() && len(found) < MaxAnnotations {
		_, line, ok := strings.Cut(scanner.Text(), " | ")
		if !ok {
			continue
		}
		a, ok := parseProblem(line, prefix)
		if !ok || seen[line] {
			continue
		}
		seen[line] = true
		found = append(found, a)
	}
	return found
}

func parseProblem(line, prefix string) (Annotation, bool) {
	m := problemLine.FindStringSubmatch(line)
	if m == nil || m[3] == "" {
		return Annotation{}, false
	}
	file := strings.TrimPrefix(m[1], strings.TrimSuffix(prefix, "/")+"/")
	file = strings.TrimPrefix(path.Clean(file), "./")
	if strings.HasPrefix(file, "../") || strings.HasPrefix(file, "/") {
		return Annotation{}, false // outside the repository: GitHub cannot show it
	}
	n, err := strconv.Atoi(m[2])
	if err != nil || n < 1 {
		return Annotation{}, false
	}
	level := "failure"
	if lower := strings.ToLower(m[3]); strings.HasPrefix(lower, "warning") {
		level = "warning"
	}
	return Annotation{Path: file, StartLine: n, EndLine: n, Level: level, Message: m[3]}, true
}
