package runner

import (
	"bytes"
	"strings"
	"sync"
	"testing"
)

func TestLineWriterPrefixesWholeLines(t *testing.T) {
	var out bytes.Buffer
	w := NewLog(&out).Writer("build")

	for _, chunk := range []string{"hel", "lo\nwor", "ld\r\n", "no newline"} {
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	w.Flush()

	want := "build | hello\nbuild | world\nbuild | no newline\n"
	if out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}

func TestLogKeepsParallelLinesWhole(t *testing.T) {
	var out bytes.Buffer
	log := NewLog(&out)

	var wg sync.WaitGroup
	for _, job := range []string{"a", "b", "c"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := log.Writer(job)
			for range 100 {
				_, _ = w.Write([]byte("line from " + job + "\n"))
			}
		}()
	}
	wg.Wait()

	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		prefix, text, _ := strings.Cut(line, " | ")
		if text != "line from "+prefix {
			t.Fatalf("mixed line: %q", line)
		}
	}
}

func TestLogMask(t *testing.T) {
	var out bytes.Buffer
	l := NewLog(&out)
	l.Mask(func(s string) string { return strings.ReplaceAll(s, "hunter2", "***") })
	w := l.Writer("build")
	_, _ = w.Write([]byte("password=hunter2\npartial hun"))
	_, _ = w.Write([]byte("ter2"))
	w.Flush()
	l.Printf("hero", "status %s", "hunter2")
	if strings.Contains(out.String(), "hunter2") {
		t.Errorf("secret in log:\n%s", out.String())
	}
}

func TestLogAddMask(t *testing.T) {
	var out strings.Builder
	l := NewLog(&out)
	l.Printf("a", "token abc123 shown")
	l.AddMask("abc123")
	l.Printf("a", "token abc123 hidden")
	l.Relay("b | abc123\n")
	if got := out.String(); got != "a | token abc123 shown\na | token *** hidden\nb | ***\n" {
		t.Errorf("log =\n%s", got)
	}
}
