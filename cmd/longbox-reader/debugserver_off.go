//go:build !debugserver

package main

// startDebugServer is a no-op without the debugserver build tag; see
// debugserver.go.
func startDebugServer(*application) {}
