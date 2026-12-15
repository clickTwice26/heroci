// Package systemd speaks the small part of systemd's sd_notify protocol
// heroci needs: telling systemd the daemon is ready, sending watchdog
// keep-alives (so a hung daemon is restarted), and announcing shutdown.
//
// Outside systemd (NOTIFY_SOCKET unset) every call does nothing, so the
// daemon runs the same way in a terminal.
package systemd

import (
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Messages for Notify.
const (
	Ready    = "READY=1"
	Stopping = "STOPPING=1"
	Watchdog = "WATCHDOG=1"
)

// Notify sends a message to systemd. It reports false, without error,
// when not running under systemd.
func Notify(message string) (bool, error) {
	socket := os.Getenv("NOTIFY_SOCKET")
	if socket == "" {
		return false, nil
	}
	if strings.HasPrefix(socket, "@") {
		socket = "\x00" + socket[1:] // Linux abstract socket
	}
	conn, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: socket, Net: "unixgram"})
	if err != nil {
		return false, err
	}
	_, err = conn.Write([]byte(message))
	if closeErr := conn.Close(); err == nil {
		err = closeErr
	}
	return err == nil, err
}

// WatchdogInterval is how often to send Watchdog: half of systemd's
// WatchdogSec, leaving a safety margin. Zero means the watchdog is off.
func WatchdogInterval() time.Duration {
	usec, err := strconv.ParseInt(os.Getenv("WATCHDOG_USEC"), 10, 64)
	if err != nil || usec <= 0 {
		return 0
	}
	if pid := os.Getenv("WATCHDOG_PID"); pid != "" && pid != strconv.Itoa(os.Getpid()) {
		return 0 // the watchdog is meant for another process
	}
	return time.Duration(usec) * time.Microsecond / 2
}
