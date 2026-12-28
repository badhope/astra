package main

import "testing"

func TestPprofListenAddrDefaultsToLoopback(t *testing.T) {
	t.Setenv("PPROF_HOST", "")
	t.Setenv("PPROF_PORT", "")
	t.Setenv("HOST", "0.0.0.0")
	if got := pprofListenAddr(); got != "127.0.0.1:8005" {
		t.Fatalf("default pprof addr = %q", got)
	}
}

func TestPprofListenAddrHonorsExplicitOverrides(t *testing.T) {
	t.Setenv("PPROF_HOST", "100.64.0.2")
	t.Setenv("PPROF_PORT", "9006")
	if got := pprofListenAddr(); got != "100.64.0.2:9006" {
		t.Fatalf("override pprof addr = %q", got)
	}
}
