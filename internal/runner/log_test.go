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
