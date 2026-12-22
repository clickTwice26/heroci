package view

import (
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/store"
)

func TestAgo(t *testing.T) {
	now := time.UnixMilli(10 * 24 * 3600 * 1000)
	for ms, want := range map[int64]string{
		0:                              "-",
		now.UnixMilli() - 5_000:        "just now",
		now.UnixMilli() - 3*60_000:     "3m ago",
		now.UnixMilli() - 5*3_600_000:  "5h ago",
		now.UnixMilli() - 3*86_400_000: "3d ago",
	} {
		if got := Ago(ms, now); got != want {
			t.Errorf("Ago(%d) = %q, want %q", ms, got, want)
		}
	}
}

func TestEnvStatus(t *testing.T) {
	broken := store.Environment{CurrentRelease: "00000003-b", LastGoodRelease: "00000002-a"}
	if got := EnvStatus(broken); !strings.Contains(got, "FAILED") {
		t.Errorf("status = %q", got)
	}
}
