package appupdate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Why this app cannot replace itself (C7 of the arch), in the order they are
// said.
const (
	OffEnv       = "off-env"
	OffSetting   = "off-setting"
	OffDev       = "dev"
	NotBundle    = "not-bundle"
	OnDMG        = "dmg"
	Translocated = "translocated"
	NotWritable  = "not-writable"
	NoSwapVolume = "volume"
	Unsigned     = "unsigned"
)

// Facts is what Eligibility decides on.
type Facts struct {
	OffEnv, OffSetting, Dev bool
	// Bundle is the .app this process runs from, "" when from none.
	Bundle                    string
	DMG, Translocated         bool
	NotWritable, NoSwapVolume bool
	// Unsigned is a running app that no team signed (TeamID).
	Unsigned bool
}

// Eligibility is why the app cannot update itself, "" when it can.
func Eligibility(f Facts) string {
	for _, c := range []struct {
		is   bool
		code string
	}{
		{f.OffEnv, OffEnv},
		{f.OffSetting, OffSetting},
		{f.Dev, OffDev},
		{f.Bundle == "", NotBundle},
		{f.DMG, OnDMG},
		{f.Translocated, Translocated},
		{f.NotWritable, NotWritable},
		{f.NoSwapVolume, NoSwapVolume},
		{f.Unsigned, Unsigned},
	} {
		if c.is {
			return c.code
		}
	}
	return ""
}

// getuid is who owns what this app may replace or remove.
var getuid = os.Getuid

// Bundle is the first .app in the path of exe, links resolved; "" when none.
func Bundle(exe string) string {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return ""
	}
	parts := strings.Split(real, string(os.PathSeparator))
	for i, p := range parts[:len(parts)-1] {
		if strings.HasSuffix(p, ".app") {
			return strings.Join(parts[:i+1], string(os.PathSeparator))
		}
	}
	return ""
}

// Look fills in f what the disk says about exe. It writes beside the app, to
// try, only where an update is still possible: never when off or a dev build.
func (f Facts) Look(exe string) Facts {
	f.Bundle = Bundle(exe)
	if f.OffEnv || f.OffSetting || f.Dev || f.Bundle == "" {
		return f
	}
	f.DMG = strings.HasPrefix(f.Bundle, "/Volumes/") && readOnlyVolume(f.Bundle)
	f.Translocated = strings.Contains(f.Bundle, "/AppTranslocation/")
	if f.DMG || f.Translocated {
		return f
	}
	beside := filepath.Dir(f.Bundle)
	// Another user's app could be exchanged by an admin, but the old one
	// could not be removed after.
	info, err := os.Lstat(f.Bundle)
	if f.NotWritable = err != nil || !owned(info) || probeWritable(beside) != nil; !f.NotWritable {
		f.NoSwapVolume = probeSwap(beside) != nil
	}
	return f
}

const probePattern = ".orch-probe-*"

// probeWritable makes and removes a folder in dir.
func probeWritable(dir string) error {
	p, err := os.MkdirTemp(dir, probePattern)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// probeSwap exchanges two empty folders in dir, as the install would the app.
func probeSwap(dir string) (err error) {
	var made [2]string
	defer func() {
		for _, p := range made {
			if p != "" {
				err = errors.Join(err, os.Remove(p))
			}
		}
	}()
	for i := range made {
		if made[i], err = os.MkdirTemp(dir, probePattern); err != nil {
			return err
		}
	}
	return swap(made[0], made[1])
}
