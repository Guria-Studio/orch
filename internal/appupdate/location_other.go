//go:build !darwin

package appupdate

import "errors"

// The app updates itself on macOS only.
func swap(_, _ string) error { return errors.New("folders cannot be exchanged here") }

func cloneTree(_, _ string) error { return errors.New("folders cannot be cloned here") }

func readOnlyVolume(string) bool { return false }
