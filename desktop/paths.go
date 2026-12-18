package main

import "os"

// userHomeDir, userConfigDir and userCacheDir are os.UserHomeDir,
// os.UserConfigDir and os.UserCacheDir. Every lookup of the person's own
// directories goes through them, so the tests can refuse the real ones
// (hermetic_test.go): a test that resolves the real desktop.json or ~/.orch
// writes the person's settings.
var (
	userHomeDir   = os.UserHomeDir
	userConfigDir = os.UserConfigDir
	userCacheDir  = os.UserCacheDir
)
