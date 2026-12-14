package main

import (
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace/sshx"
)

// The server binaries (C8, decision D10 of docs/arch/002-remote-workspace.md):
// four gzipped `orch` builds the desktop build puts next to the app, one per
// server platform, and a SHA256SUMS of the uncompressed binaries. They let a
// server be installed with no internet on it (NFR-13).
//
// The install key is <version>-<first 12 hex of the uncompressed binary's
// sha256>: two `dev` builds never share an install directory, and "the same
// version" means the same bytes. The digest comes from SHA256SUMS, which the
// build wrote once; it is never recomputed per connect (the binary is ~20 MB
// and gunzipping it each time would be the cost of a connect).

const (
	// serverSumsName is the checksum file beside the binaries.
	serverSumsName = "SHA256SUMS"
	// maxServerSums caps the checksum file read: four short lines.
	maxServerSums = 16 << 10
	// installKeyHex is how many hex digits of the digest the key carries.
	installKeyHex = 12
)

// serverPlatforms is every platform a server binary is built for, in the
// order of the .goreleaser.yaml matrix; SHA256SUMS must name exactly these.
var serverPlatforms = [...]struct{ OS, Arch string }{
	{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"},
}

// serverBinName is a platform's uncompressed name, as SHA256SUMS lists it;
// the file in the bundle is that name plus ".gz".
func serverBinName(goos, goarch string) string { return "orch_" + goos + "_" + goarch }

// ServerBinary is one server build in the app: its install key and a reader
// of its gzip stream (what the installer pipes to `gunzip` on the server).
type ServerBinary struct {
	OS, Arch string
	// Key is the install key, valid for sshx.ValidInstallKey.
	Key string
	// Path is the .gz file.
	Path string
}

// Open is the gzip stream of the binary; the caller closes it.
func (b *ServerBinary) Open() (io.ReadCloser, error) {
	f, err := os.Open(b.Path)
	if err != nil {
		return nil, noServerBinary(b.OS, b.Arch)
	}
	return f, nil
}

// ServerBinaries is a bundle directory read and checked once.
type ServerBinaries struct {
	dir     string
	version string
	sums    map[string]string // name (no .gz) -> full sha256 hex
}

func noServerBinary(goos, goarch string) error {
	return codedErr("remote.no_server_binary",
		"this app has no server binary for "+goos+"/"+goarch,
		"os", goos, "arch", goarch)
}

// serverDirs is where the binaries are, given the executable's directory:
// the macOS bundle's Resources/server (exe is Contents/MacOS/<app>), then
// <exedir>/server, which is desktop/bin/server under `wails3 dev` on Linux
// and Windows (the exe is bin/orch).
//
// Under `wails3 dev` on macOS the exe is bin/orch.dev.app/Contents/MacOS/orch,
// a bundle the darwin run task deletes and rebuilds on every launch, so
// build:server's bin/server sits beside the bundle, not in it. Only a
// <name>.dev.app looks there: a release bundle never reads a server/ that
// happens to be next to it (in /Applications, say).
func serverDirs(exeDir string) []string {
	dirs := []string{
		filepath.Join(exeDir, "..", "Resources", "server"),
		filepath.Join(exeDir, "server"),
	}
	contents := filepath.Dir(filepath.Clean(exeDir))
	app := filepath.Dir(contents)
	if filepath.Base(exeDir) == "MacOS" && filepath.Base(contents) == "Contents" && strings.HasSuffix(filepath.Base(app), ".dev.app") {
		dirs = append(dirs, filepath.Join(filepath.Dir(app), "server"))
	}
	return dirs
}

// findServerBinaries opens the bundle next to the running executable.
func findServerBinaries(ver string) (*ServerBinaries, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, noServerBinary("", "")
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return openServerBinaries(serverDirs(filepath.Dir(exe)), ver)
}

// openServerBinaries uses the first directory of dirs that holds SHA256SUMS.
// None having it is remote.no_server_binary; a SHA256SUMS that is not exactly
// one well-formed line per platform is remote.checksum {detail}.
func openServerBinaries(dirs []string, ver string) (*ServerBinaries, error) {
	for _, dir := range dirs {
		f, err := os.Open(filepath.Join(dir, serverSumsName))
		if err != nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(f, maxServerSums+1))
		f.Close()
		if err != nil || len(raw) > maxServerSums {
			return nil, badSums("unreadable or too long")
		}
		sums, err := parseServerSums(string(raw))
		if err != nil {
			return nil, err
		}
		return &ServerBinaries{dir: dir, version: ver, sums: sums}, nil
	}
	return nil, noServerBinary("", "")
}

func badSums(detail string) error {
	return codedErr("remote.checksum", "the server binaries' "+serverSumsName+" is not valid: "+detail, "detail", detail)
}

// parseServerSums reads `<64 hex>  <name>` lines (sha256sum's format, a
// leading '*' on the name allowed). The names must be exactly the platform
// list, each once: an extra, a missing or a repeated name is refused.
func parseServerSums(text string) (map[string]string, error) {
	want := make(map[string]bool, len(serverPlatforms))
	for _, p := range serverPlatforms {
		want[serverBinName(p.OS, p.Arch)] = true
	}
	sums := make(map[string]string, len(want))
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		digest, name, ok := strings.Cut(line, " ")
		name = strings.TrimPrefix(strings.TrimPrefix(name, " "), "*")
		if !ok || len(digest) != 64 || !want[name] {
			return nil, badSums("unexpected line")
		}
		if _, err := hex.DecodeString(digest); err != nil {
			return nil, badSums("not a sha256 for " + name)
		}
		if _, dup := sums[name]; dup {
			return nil, badSums("repeated " + name)
		}
		sums[name] = strings.ToLower(digest)
	}
	if len(sums) != len(want) {
		return nil, badSums("a platform is missing")
	}
	return sums, nil
}

// For is the server binary for a platform: remote.no_server_binary {os,
// arch} when the platform has no build or its .gz is not in the bundle.
func (s *ServerBinaries) For(goos, goarch string) (*ServerBinary, error) {
	name := serverBinName(goos, goarch)
	sum, ok := s.sums[name]
	if !ok {
		return nil, noServerBinary(goos, goarch)
	}
	path := filepath.Join(s.dir, name+".gz")
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return nil, noServerBinary(goos, goarch)
	}
	key := installKey(s.version, sum)
	if err := sshx.ValidInstallKey(key); err != nil {
		return nil, badSums("install key " + key)
	}
	return &ServerBinary{OS: goos, Arch: goarch, Key: key, Path: path}, nil
}

// installKey is <version>-<first 12 hex of sum>. A version byte outside
// [A-Za-z0-9._+-] becomes '-' (a `git describe` can carry a '/' in a branch
// name), and the version is cut so the whole key stays within
// sshx.MaxInstallKey; the digest part is what tells two builds apart.
func installKey(ver, sum string) string {
	tail := "-" + sum[:installKeyHex]
	b := []byte(ver)
	if len(b) == 0 {
		b = []byte("dev")
	}
	if max := sshx.MaxInstallKey - len(tail); len(b) > max {
		b = b[:max]
	}
	for i, c := range b {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.', c == '_', c == '+', c == '-':
		default:
			b[i] = '-'
		}
	}
	return string(b) + tail
}
