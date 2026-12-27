//go:build !darwin || ios || purego || !cgo

package main

// sessionEnding is only known on macOS (sessionend_darwin.go), and only there
// does the app update itself.
func sessionEnding() bool { return false }
