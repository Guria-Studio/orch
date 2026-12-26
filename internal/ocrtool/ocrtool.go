// Package ocrtool tells what is known of the Open Code Review CLI, `ocr`, on
// this machine. It is a leaf: the window asks it too, and may import nothing
// that runs a project's commands.
package ocrtool

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// MinOCRVersion is the oldest Open Code Review orch uses: 1.15.1, the only
// version whose output was captured (internal/verify/testdata/ocr). The
// security floor is lower, 1.11.1: before it a file of the repository could
// read local files into the prompt (GHSA-wwg6-qfxw-xffj).
const MinOCRVersion = "1.15.1"

const ocrCheckTimeout = 5 * time.Second

// OCRCheck is what is known of the `ocr` on this machine.
type OCRCheck struct {
	Installed bool
	// Version is "" when it could not be told.
	Version string
	TooOld  bool
	// Other is the path of an `ocr` that is not Open Code Review.
	Other string
	// Problem is why an installed ocr could not be checked.
	Problem string
}

var semver = regexp.MustCompile(`\d+\.\d+\.\d+`)

// CheckOCR finds `ocr` on the PATH of environ and runs `ocr version`, and
// nothing else: it never reads OCR's settings. The command gets no key and no
// variable beyond the ones it needs to start.
func CheckOCR(ctx context.Context, environ []string) OCRCheck {
	vars := map[string]string{}
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	bin := ""
	for _, dir := range filepath.SplitList(vars["PATH"]) {
		p := filepath.Join(dir, "ocr")
		if info, err := os.Stat(p); filepath.IsAbs(dir) && err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			bin = p
			break
		}
	}
	if bin == "" {
		return OCRCheck{}
	}
	ctx, cancel := context.WithTimeout(ctx, ocrCheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "version") // #nosec G204 -- the ocr on the person's PATH
	cmd.Env = []string{"OCR_NO_UPDATE=1"}
	for _, k := range []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL"} {
		if v, ok := vars[k]; ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	// Its own group, so that what it started ends with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	switch {
	case ctx.Err() != nil:
		return OCRCheck{Installed: true, Problem: "`ocr version` did not answer in time"}
	case err != nil:
		return OCRCheck{Installed: true, Problem: "`ocr version` failed: " + err.Error()}
	}
	// The first line only: what follows is its address.
	first, _, _ := strings.Cut(string(out), "\n")
	// Open Code Review says its name first; anything else is another program.
	if f := strings.Fields(first); len(f) == 0 || f[0] != "open-code-review" {
		return OCRCheck{Installed: true, Other: bin}
	}
	m := semver.FindStringSubmatch(first)
	if m == nil {
		return OCRCheck{Installed: true, Problem: "`ocr version` printed no version number"}
	}
	return OCRCheck{Installed: true, Version: m[0], TooOld: older(m[0], MinOCRVersion)}
}

// older reports whether the x.y.z version a comes before b.
func older(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range bs {
		x, _ := strconv.Atoi(as[i])
		y, _ := strconv.Atoi(bs[i])
		if x != y {
			return x < y
		}
	}
	return false
}
