// Command checkarchive applies the app's own archive check (appupdate.Inspect)
// to an update archive just built, so that the release publishes nothing that
// installed apps would refuse:
//
//	go run ./internal/appupdate/checkarchive <orch-desktop_…_macos_universal.zip>
//
// desktop/scripts/update-archive.sh runs it.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/Guria-Studio/orch/internal/appupdate"
)

func main() {
	if err := check(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "checkarchive:", err)
		os.Exit(1)
	}
}

func check(args []string) error {
	if len(args) != 1 {
		return errors.New("give the archive")
	}
	info, err := os.Stat(args[0]) // #nosec G703 -- a release tool, on the path it is given
	if err != nil {
		return err
	}
	return appupdate.Inspect(args[0], appupdate.Unpacked(info.Size()))
}
