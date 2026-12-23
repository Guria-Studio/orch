package sshx

// Install (docs/arch/002-remote-workspace.md, C7 *Install*, D11, FR-10,
// FR-13, NFR-9, NFR-12). When the probe found no key, a second ssh session
// runs InstallScript with the server binary on its stdin: the script writes
// it into a fresh temporary directory under ~/.orch/bin, checks it, renames
// the directory to ~/.orch/bin/<key> and points ~/.orch/bin/current at it.
// ClassifyInstall turns the session's failure into a coded message and
// Upload writes the binary to ssh's stdin, reporting the bytes written.

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Placeholders InstallCommand fills in besides KeyPlaceholder. None of them
// is user data: the version and the sha256 come from the app's own build and
// are checked (ValidInstallKey's alphabet, 64 hex digits) before they are put
// in the script; the gzip flag is "1" or "" and the size a decimal number.
const (
	versionPlaceholder = "{version}"
	shaPlaceholder     = "{sha}"
	gzipPlaceholder    = "{gz}"
	sizePlaceholder    = "{size}"
)

// InstallScript is the remote command of the install session. Like
// ProbeAttachScript it runs under `exec /bin/sh -c '…'` (any login shell) and
// its inner text holds no single quote and no `!`.
//
// Steps, each failure reported on stderr as one "ORCH-INSTALL <reason>" line
// before exit 1 (ClassifyInstall reads it):
//
//  1. umask 077; mkdir -p ~/.orch/bin; mktemp -d ~/.orch/bin/.install.XXXXXX
//     (home_not_writable). A trap removes that directory and the temporary
//     symlink on any exit, so a failure never leaves a half-written binary
//     where a key would be.
//  2. cat stdin until EOF into the temp dir (cat reads nothing more than its
//     input). With neither sha256sum nor shasum on PATH, what arrived must be
//     {size} bytes long (size): an upload that was cut short can still answer
//     --version. gunzip it when {gz} is 1 (gunzip).
//  3. sha256 with sha256sum or else `shasum -a 256` when either is on PATH,
//     compared with {sha} (checksum).
//  4. chmod 0755 and run `orch --version` (noexec when the shell cannot
//     execute it, status 126), whose output must be exactly
//     "orch version {version}" (version).
//  5. mv of the temp directory to ~/.orch/bin/{key}: one rename(2). A key
//     already there is kept and the new copy dropped (rename).
//  6. a symlink ~/.orch/bin/.current.<pid> -> {key} renamed over
//     ~/.orch/bin/current (`mv -T` on Linux, `mv -h` on macOS: neither follows
//     the old link into the directory it names; `ln -sfn`, not atomic, only
//     where neither exists) (current).
//
// It prints "ORCH-INSTALLED {key}" on stdout when done. Nothing outside
// ~/.orch is written.
const InstallScript Script = `exec /bin/sh -c '` +
	`umask 077; ` +
	`B="$HOME/.orch/bin"; d=""; l="$B/.current.$$"; ` +
	`cleanup() { if [ -n "$d" ]; then rm -rf "$d"; fi; rm -f "$l"; }; ` +
	`trap cleanup EXIT; trap "exit 1" HUP INT TERM; ` +
	`fail() { echo "ORCH-INSTALL $1" >&2; exit 1; }; ` +
	`mkdir -p "$B" || fail home_not_writable; ` +
	`d=$(mktemp -d "$B/.install.XXXXXX") || { d=""; fail home_not_writable; }; ` +
	`t="${d##*/}"; ` +
	`cat > "$d/orch.in" || fail write; ` +
	`s=""; if command -v sha256sum >/dev/null 2>&1; then s="sha256sum"; ` +
	`elif command -v shasum >/dev/null 2>&1; then s="shasum -a 256"; ` +
	`else n=$(wc -c < "$d/orch.in") || fail size; [ $n -eq {size} ] || fail size; fi; ` +
	`if [ "{gz}" = 1 ]; then ` +
	`gunzip -c < "$d/orch.in" > "$d/orch" || fail gunzip; rm -f "$d/orch.in"; ` +
	`else mv "$d/orch.in" "$d/orch" || fail write; fi; ` +
	`if [ -n "$s" ]; then h=$($s < "$d/orch") || fail checksum; ` +
	`[ "${h%% *}" = "{sha}" ] || fail checksum; fi; ` +
	`chmod 0755 "$d/orch" || fail chmod; ` +
	`o=$("$d/orch" --version 2>/dev/null); r=$?; ` +
	`if [ "$r" -eq 126 ]; then fail noexec; fi; ` +
	`if [ "$o" = "orch version {version}" ]; then :; else fail version; fi; ` +
	`if [ -d "$B/{key}" ]; then :; ` +
	`elif mv "$d" "$B/{key}"; then d=""; if [ -e "$B/{key}/$t" ]; then rm -rf "$B/{key}/$t"; fi; ` +
	`else fail rename; fi; ` +
	`ln -s "{key}" "$l" || fail current; ` +
	`mv -T "$l" "$B/current" 2>/dev/null || mv -h "$l" "$B/current" 2>/dev/null || ln -sfn "{key}" "$B/current" || fail current;` +
	`echo "ORCH-INSTALLED {key}"'`

// InstallSpec is what the install session needs to know about the binary it
// receives.
type InstallSpec struct {
	Key     string // the install key, <version>-<sha12> (ValidInstallKey)
	Version string // what `orch --version` must print after "orch version "
	SHA256  string // hex sha256 of the uncompressed binary
	Gzip    bool   // the bytes sent are gzipped (the probe found gunzip)
	Size    int64  // how many bytes are sent, gzipped when Gzip is set
}

// shaRe is a sha256 in hex.
var shaRe = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// InstallCommand is InstallScript with spec in it. It refuses a key or a
// version ValidInstallKey would refuse, a sha256 that is not 64 hex digits
// and a size that is not positive, so nothing but those fixed alphabets
// reaches the server's shell.
func InstallCommand(spec InstallSpec) (Command, error) {
	if err := ValidInstallKey(spec.Version); err != nil {
		return Command{}, fmt.Errorf("sshx: not a valid version: %q", spec.Version)
	}
	if !shaRe.MatchString(spec.SHA256) {
		return Command{}, fmt.Errorf("sshx: not a sha256: %q", spec.SHA256)
	}
	if spec.Size <= 0 {
		return Command{}, fmt.Errorf("sshx: not an upload size: %d", spec.Size)
	}
	gz := ""
	if spec.Gzip {
		gz = "1"
	}
	c, err := NewCommand(InstallScript, spec.Key)
	if err != nil {
		return Command{}, err
	}
	c.text = strings.NewReplacer(
		versionPlaceholder, spec.Version,
		shaPlaceholder, strings.ToLower(spec.SHA256),
		gzipPlaceholder, gz,
		sizePlaceholder, strconv.FormatInt(spec.Size, 10),
	).Replace(c.text)
	return c, nil
}

// installMarker starts the line InstallScript writes on stderr before it
// fails.
const installMarker = "ORCH-INSTALL "

// installReasons are the English words for the markers that have no code of
// their own; they become remote.install_failed's detail when stderr says
// nothing more useful.
var installReasons = map[string]string{
	"write":   "could not write the uploaded file",
	"gunzip":  "the uploaded file could not be decompressed (it may have been cut short)",
	"chmod":   "could not make the binary executable",
	"version": "the uploaded orch did not report the expected version",
	"rename":  "could not move the new version into place",
	"current": "could not point ~/.orch/bin/current at the new version",
}

var (
	noSpaceRe  = regexp.MustCompile(`No space left on device`)
	notWriteRe = regexp.MustCompile(`Read-only file system|Disk quota exceeded`)
)

// ClassifyInstall maps the install session's exit status and stderr to a
// coded error; nil when status is 0. Status 255 is ssh's own failure and goes
// to Classify (host names the server in those messages). Otherwise, in
// order: "No space left on device" anywhere is remote.no_space (it wins over
// the step that hit it); the home_not_writable marker, a read-only file
// system or an exceeded quota is remote.home_not_writable; the noexec marker
// is remote.noexec; the checksum and size markers are remote.checksum;
// anything else is remote.install_failed {detail}, detail being the last stderr line that is
// not a marker (cleaned and capped as in ssh.failed) or else the marker's
// reason in English.
func ClassifyInstall(status int, stderr []byte, host string) error {
	if status == 0 {
		return nil
	}
	if status == sshFailureStatus {
		if _, err := Classify(status, stderr, host); err != nil {
			return err
		}
	}
	reason, rest := splitMarker(stderr)
	switch {
	case noSpaceRe.Match(stderr):
		return workspace.NewCoded("remote.no_space",
			"sshx: no space left on the server to install orch")
	case reason == "home_not_writable" || notWriteRe.Match(stderr):
		return workspace.NewCoded("remote.home_not_writable",
			"sshx: cannot write under ~/.orch/bin on the server")
	case reason == "noexec":
		return workspace.NewCoded("remote.noexec",
			"sshx: the server cannot execute programs under ~/.orch (noexec)")
	case reason == "checksum":
		return workspace.NewCoded("remote.checksum",
			"sshx: the uploaded server binary did not match its sha256")
	case reason == "size":
		return workspace.NewCoded("remote.checksum",
			"sshx: the uploaded server binary did not arrive with the size it was sent with")
	}
	detail := lastLine(rest)
	if detail == "" {
		detail = installReasons[reason]
	}
	if detail == "" {
		detail = fmt.Sprintf("the install exited with status %d", status)
	}
	return workspace.NewCoded("remote.install_failed",
		"sshx: could not install orch on the server: "+detail, "detail", detail)
}

// splitMarker finds the last "ORCH-INSTALL <reason>" line of stderr and
// returns its reason and stderr without the marker lines.
func splitMarker(stderr []byte) (reason string, rest []byte) {
	var keep [][]byte
	for _, l := range bytes.Split(stderr, []byte("\n")) {
		t := bytes.TrimSuffix(l, []byte("\r"))
		if bytes.HasPrefix(t, []byte(installMarker)) {
			reason = strings.TrimSpace(string(t[len(installMarker):]))
			continue
		}
		keep = append(keep, l)
	}
	return reason, bytes.Join(keep, []byte("\n"))
}

// ProgressInterval is how often Upload reports the bytes written (NFR-9).
const ProgressInterval = 500 * time.Millisecond

// Ticker starts a ticker of period d: its channel and the function that
// stops it. Tests inject one whose channel they send on.
type Ticker func(d time.Duration) (c <-chan time.Time, stop func())

// RealTicker is time.NewTicker.
func RealTicker(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTicker(d)
	return t.C, t.Stop
}

// Upload copies src to dst (the install session's stdin) and closes nothing.
// On every tick of a ProgressInterval ticker started with tick (RealTicker
// when nil) it calls report with the bytes dst has accepted so far, and once
// more with the total when the copy ends. report runs in Upload's goroutine,
// never concurrently with itself. It returns the bytes written and the
// copy's error.
func Upload(dst io.Writer, src io.Reader, tick Ticker, report func(written int64)) (int64, error) {
	if tick == nil {
		tick = RealTicker
	}
	if report == nil {
		report = func(int64) {}
	}
	cw := &countingWriter{w: dst}
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(cw, src)
		done <- err
	}()
	c, stop := tick(ProgressInterval)
	defer stop()
	for {
		select {
		case <-c:
			report(cw.n.Load())
		case err := <-done:
			n := cw.n.Load()
			report(n)
			return n, err
		}
	}
}

// countingWriter counts the bytes its writer accepted.
type countingWriter struct {
	w io.Writer
	n atomic.Int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n.Add(int64(n))
	return n, err
}
