package cli

import (
	"strconv"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// parseRunID reads the run number argument; "42" and "#42" both work.
func parseRunID(args []string) (int64, error) {
	if len(args) != 1 {
		return 0, errcode.New(errcode.Usage, "give one run number, for example: 42")
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(args[0], "#"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errcode.New(errcode.Usage, "%q is not a run number", args[0])
	}
	return id, nil
}

func clock(ms int64) string {
	return time.UnixMilli(ms).Format("2006-01-02 15:04:05")
}
