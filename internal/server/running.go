package server

import (
	"net"
	"time"
)

// serverRunning reports whether a hero serve answers on its control socket.
func serverRunning(socket string) bool {
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// Running reports whether hero serve is running on the data directory.
func Running(dataDir string) bool { return serverRunning(SocketPath(dataDir)) }
