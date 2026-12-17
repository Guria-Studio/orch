package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// The orch this Mac's app runs itself: `orch init` in a folder (init.go),
// `orch mcp` for a conversation (chat.go) and what Settings > About shows.
//
// The app carries an orch build per server platform beside it
// (Contents/Resources/server, serverbin.go), stamped with the app's own
// version. The one for this Mac's OS and architecture comes first: it is
// unpacked once to ~/.orch/bin/<install key>/orch, the layout a server gets
// (so `orch upgrade` leaves it to the app, update.IDEInstalled), and checked
// against SHA256SUMS each time the app starts using it. With no bundle (a
// `go run`, a dev build before `wails3 task build:server`) or one that fails
// its checksum, the orch on PATH answers; Settings shows which one, and says
// when a PATH orch is of another version than the app.

const (
	// orchBundled and orchOnPath are localOrch.Source.
	orchBundled = "bundled"
	orchOnPath  = "path"
	// maxOrchBinary caps what is unpacked from a .gz: a real build is ~20 MB.
	maxOrchBinary = 256 << 20
)

// localOrch is the orch the app runs: its path ("" when there is none) and
// where it came from.
type localOrch struct {
	Path   string
	Source string
}

// orchResolver finds localOrch; tests build their own.
type orchResolver struct {
	goos, goarch string
	// home holds .orch/bin, where the bundled build is unpacked.
	home     string
	bundle   func() (*ServerBinaries, error)
	lookPath func(string) (string, error)

	mu sync.Mutex
	// unpacked is the bundled build once checked in this process.
	unpacked string
}

// appOrch is the running app's resolver.
var appOrch = sync.OnceValue(func() *orchResolver {
	home, _ := os.UserHomeDir()
	return &orchResolver{
		goos: runtime.GOOS, goarch: runtime.GOARCH, home: home,
		bundle:   func() (*ServerBinaries, error) { return findServerBinaries(version) },
		lookPath: exec.LookPath,
	}
})

// resolve is the bundled build when it is there and sound, else PATH's orch,
// else none.
func (r *orchResolver) resolve() localOrch {
	if p := r.bundled(); p != "" {
		return localOrch{Path: p, Source: orchBundled}
	}
	if p, err := r.lookPath("orch"); err == nil {
		return localOrch{Path: p, Source: orchOnPath}
	}
	return localOrch{}
}

// bundled is the path of the bundled build for this host, unpacked and
// checked, or "" when there is none to use.
func (r *orchResolver) bundled() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.unpacked != "" {
		if st, err := os.Stat(r.unpacked); err == nil && st.Mode().IsRegular() {
			return r.unpacked
		}
		r.unpacked = ""
	}
	if r.home == "" || r.bundle == nil {
		return ""
	}
	sb, err := r.bundle()
	if err != nil {
		return ""
	}
	bin, err := sb.For(r.goos, r.goarch)
	if err != nil {
		return ""
	}
	want := sb.sums[serverBinName(r.goos, r.goarch)]
	dest := filepath.Join(r.home, ".orch", "bin", bin.Key, "orch")
	if sum, err := fileSHA256(dest); err == nil && sum == want {
		r.unpacked = dest
		return dest
	}
	if err := unpackOrch(bin, dest, want); err != nil {
		log.Printf("orch-desktop: the bundled orch: %v; using the one on PATH", err)
		return ""
	}
	r.unpacked = dest
	return dest
}

// unpackOrch gunzips bin into a temporary file beside dest, checks its
// sha256 against want and renames it over dest: a failed or interrupted
// unpack never leaves a binary at dest.
func unpackOrch(bin *ServerBinary, dest, want string) error {
	in, err := bin.Open()
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	zr, err := gzip.NewReader(in)
	if err != nil {
		return fmt.Errorf("%s: %w", bin.Path, err)
	}
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".orch-unpack-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(zr, maxOrchBinary+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("unpacking %s: %w", bin.Path, err)
	}
	if n > maxOrchBinary {
		return fmt.Errorf("unpacking %s: larger than %d bytes", bin.Path, maxOrchBinary)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return errors.New(bin.Path + " does not match its " + serverSumsName)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil { // #nosec G302 -- an executable
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

// fileSHA256 is the hex sha256 of the file at path.
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- the app's own unpacked binary
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// orchBin is the orch this Mac's host runs (`orch init`, a local project's
// `orch run`: local.Options.OrchBinFunc): orchCommand when a test set it, else the
// resolved orch, else plain "orch" so the error says it is missing (never
// "", which the workspace's Init reads as "this executable").
func orchBin() string {
	if orchCommand != "orch" {
		return orchCommand
	}
	if o := appOrch().resolve(); o.Path != "" {
		return o.Path
	}
	return "orch"
}

// orchVersionMismatch reports whether out, an `orch --version` answer, names
// another version than the app's. A dev app, or no answer, compares nothing.
func orchVersionMismatch(app, out string) bool {
	out = strings.TrimSpace(out)
	if app == "" || app == "dev" || out == "" || out == "unknown" {
		return false
	}
	return strings.TrimSpace(strings.TrimPrefix(out, "orch version")) != app
}
