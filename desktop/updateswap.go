package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"github.com/Guria-Studio/orch/internal/appupdate"
	"github.com/Guria-Studio/orch/internal/telemetry/capture/appcapture"
	"github.com/Guria-Studio/orch/internal/update"
)

// The install of a ready update (docs/arch/008-desktop-auto-update.md, D6 to
// D8): the running app starts itself again as a helper, which waits for it to
// end and exchanges the apps. The swap, the running lock and the clean-up are
// internal/appupdate.

// The helper's seams, which only tests change.
var (
	updateHelperDev      = devBuild
	updateHelperVerifier = newVerifier
	updateHelperWait     time.Duration // zero is appupdate's
	updateHelperStop     func(step string) bool
)

// releaseUpdateLock keeps the running lock's file open for the process's life.
var releaseUpdateLock func()

// selfChecked answers the self-check another version's helper asks before it
// puts this one in its place (appupdate.SelfCheckArg): the version, and
// nothing else. It is main()'s first line.
func selfChecked() bool {
	return appupdate.AnswerSelfCheck(os.Args[1:], version, os.Stdout)
}

// runUpdateHelperIfRequested runs the helper and exits, in a process started
// by spawnUpdateHelper.
func runUpdateHelperIfRequested() {
	if os.Getenv(appupdate.SwapEnv) != "1" {
		return
	}
	runUpdateHelper()
	os.Exit(0)
}

func runUpdateHelper() {
	pid, relaunch, err := appupdate.SwapRequest(os.Getenv)
	// Not for the programs this one starts, the app it opens among them.
	for _, name := range []string{appupdate.SwapEnv, appupdate.SwapPIDEnv, appupdate.SwapRelaunchEnv} {
		_ = os.Unsetenv(name)
	}
	if err != nil {
		log.Printf("orch-desktop: update helper: %v", err)
		return
	}
	if updateHelperDev {
		return
	}
	// Taken before anything else: it tells a parent that has ended from one
	// that was never this process's.
	ended := appupdate.ParentEnded(pid)
	store := desktopUpdates.store()
	if dir, err := store.Dir(); err == nil {
		if f, err := appupdate.OpenSwapLog(dir); err == nil {
			defer func() { _ = f.Close() }()
			log.SetOutput(f)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		log.Printf("orch-desktop: update helper: %v", err)
		return
	}
	target := appupdate.Bundle(exe)
	s := appupdate.NewSwapper(store, target, version, runTool)
	s.Verify = updateHelperVerifier(runTool, target)
	s.ParentEnded, s.Wait, s.Stop = ended, updateHelperWait, updateHelperStop
	log.Printf("orch-desktop: update helper %s waits for %d (relaunch %v)", version, pid, relaunch)
	if err := s.Swap(context.Background(), relaunch); err != nil {
		log.Printf("orch-desktop: update helper: %v", err)
		appcapture.InstallFailed(version, err)
		return
	}
	log.Print("orch-desktop: update helper done")
}

// holdUpdateLock takes the running lock, for release builds, and clears what
// an install left. True means the app was replaced while this process was
// starting and the new one is opening: this one must end.
func holdUpdateLock(current string) (reopened bool) {
	if devBuild || !update.IsRelease(current) {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		log.Printf("orch-desktop: update: %v", err)
		return false
	}
	releaseUpdateLock, reopened = appupdate.Start(context.Background(), desktopUpdates.store(),
		appupdate.Bundle(exe), current, slices.Contains(os.Args[1:], appupdate.ReopenedArg), runTool)
	return reopened
}

// spawnUpdateHelper starts the running app again as the helper, on its own:
// it outlives this process. With relaunch it opens the app when done.
//
// The helper is the installed program itself, which only who can change the
// app can write. The exchange renames its folder and does not touch the file,
// so it runs on from where the old app went.
func spawnUpdateHelper(relaunch bool) error {
	if devBuild {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("finding the app to install the update: %w", err)
	}
	again := "0"
	if relaunch {
		again = "1"
	}
	cmd := exec.Command(exe) // #nosec G204 -- this same program
	cmd.Env = append(os.Environ(), appupdate.SwapEnv+"=1",
		appupdate.SwapPIDEnv+"="+strconv.Itoa(os.Getpid()), appupdate.SwapRelaunchEnv+"="+again)
	cmd.Dir = string(os.PathSeparator)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting the update helper: %w", err)
	}
	return cmd.Process.Release()
}
