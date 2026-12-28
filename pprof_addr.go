package main

import (
	"net"
	"os"
	"strings"
)

// pprofListenAddr keeps the debug pprof server on loopback unless an operator
// explicitly sets PPROF_HOST. The main application HOST may be 0.0.0.0, which
// must never silently expose profiling endpoints to the public network.
func pprofListenAddr() string {
	host := strings.TrimSpace(os.Getenv("PPROF_HOST"))
	if host == "" {
		host = "127.0.0.1"
	}
	port := strings.TrimSpace(os.Getenv("PPROF_PORT"))
	if port == "" {
		port = "8005"
	}
	return net.JoinHostPort(host, port)
}
