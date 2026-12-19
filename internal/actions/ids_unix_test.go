//go:build !windows

package actions

import (
	"os"
	"strconv"
)

func currentIDs() string { return strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid()) }
