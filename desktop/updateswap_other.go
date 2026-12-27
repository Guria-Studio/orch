//go:build !unix

package main

import "os/exec"

// The app updates itself on macOS only.
func detach(*exec.Cmd) {}
