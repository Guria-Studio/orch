package verify

import (
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/Guria-Studio/orch/internal/ocrtool"
)

// ocrCopy is what starts the name of a review's temporary folder.
const ocrCopy = "orch-ocr-"

// The two names only orch makes: the temporary folder of a review's copy, and
// Open Code Review's session folder for that copy, named after its path.
var (
	copyName    = regexp.MustCompile(`^` + ocrCopy + `[0-9]+$`)
	sessionName = regexp.MustCompile(`-` + ocrCopy + `[0-9]+-repo$`)
)

// leftoverAge is past any review that is still running.
const leftoverAge = 24 * time.Hour

// SweepOCRLeftovers removes the copies and Open Code Review sessions, both of
// which hold code, that an orch killed mid-review left behind over a day ago.
// A link with one of those names is left alone.
func SweepOCRLeftovers(now time.Time) {
	sweep := func(dir string, name *regexp.Regexp) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return // most often it was never made
		}
		for _, e := range entries {
			info, err := e.Info()
			if err != nil || !e.IsDir() || !name.MatchString(e.Name()) || now.Sub(info.ModTime()) < leftoverAge {
				continue
			}
			path := filepath.Join(dir, e.Name())
			if err := os.RemoveAll(path); err != nil {
				slog.Warn("verify: removing what an earlier Open Code Review left failed; it holds code", "folder", path, "err", err)
			}
		}
	}
	sweep(os.TempDir(), copyName)
	if home, err := ocrtool.Home(); err == nil {
		sweep(filepath.Join(home, "sessions"), sessionName)
	}
}
