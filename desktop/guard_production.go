//go:build production

package main

// devBuild: see guard_dev.go. Every release build (`wails3 build`, `task
// package`) passes -tags production.
const devBuild = false
