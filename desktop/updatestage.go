package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/Guria-Studio/orch/internal/appupdate"
	"github.com/Guria-Studio/orch/internal/update"
)

// The stager downloads a newer app, verifies it and keeps it in the config
// folder's updates/<version>/orch.app (docs/arch/008-desktop-auto-update.md,
// D3 and D4). Nothing here replaces the running app. pkg/updater streams,
// digests and unpacks; what it cannot do is internal/appupdate.

type (
	commandRunner = appupdate.Runner
	verifier      = appupdate.Verifier
	verifyError   = appupdate.VerifyError
)

// runTool is the real commandRunner.
func runTool(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- the system's own tools, on paths this app made
	// A child that keeps the pipe does not outlive the deadline.
	cmd.WaitDelay = 5 * time.Second
	return cmd.CombinedOutput()
}

type stager struct {
	// store is the checker's: state.json has one way in.
	store   *appupdate.Store
	current string
	// dev is a build without the production tag: it makes, reads and deletes
	// nothing.
	dev    bool
	verify verifier
	run    commandRunner
	client *http.Client
	// beside is the folder of the running app, where pkg/updater stages.
	beside func() (string, error)
	// free is a volume's free space; nil asks the system.
	free func(path string) (uint64, error)
}

// besideApp is pkg/updater's own choice of folder: the one holding the .app
// this process runs from, or the executable.
func besideApp() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	parts := strings.Split(filepath.Clean(exe), string(os.PathSeparator))
	for i, p := range parts {
		if runtime.GOOS == "darwin" && strings.HasSuffix(p, ".app") {
			exe = strings.Join(parts[:i+1], string(os.PathSeparator))
			break
		}
	}
	return filepath.Dir(exe), nil
}

func (s *stager) off() bool { return s.dev || !update.IsRelease(s.current) }

func (s *stager) keep() (*appupdate.Keep, error) {
	beside := s.beside
	if beside == nil {
		beside = besideApp
	}
	dir, err := beside()
	if err != nil {
		return nil, fmt.Errorf("finding the app's folder: %w", err)
	}
	return &appupdate.Keep{Store: s.store, Beside: dir, Current: s.current}, nil
}

// Fetch downloads and verifies the app of m and keeps it as the ready update.
// A failure or a cancelled ctx leaves nothing of it, and the update kept
// before as it was. It does nothing when m offers no newer app, or the one
// already kept. appupdate.Reason says why it failed.
func (s *stager) Fetch(ctx context.Context, m update.Manifest, progress func(int)) error {
	if s.off() || m.Archive == nil || !update.Less(s.current, m.Version) {
		return nil
	}
	if err := m.Validate(); err != nil {
		return &appupdate.Failure{Reason: appupdate.ReasonChecksum, Err: err}
	}
	k, err := s.keep()
	if err != nil {
		return &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	}
	unlock, err := k.Lock()
	if errors.Is(err, appupdate.ErrBusy) {
		return err
	}
	if err != nil {
		return &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	}
	defer unlock()
	if v, _, ok := k.Ready(); ok && v == m.Version {
		return nil
	}
	if err := k.CleanLocked(); err != nil {
		return &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	}
	dir, err := s.store.Dir()
	if err != nil {
		return &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	}
	free := s.free
	if free == nil {
		free = appupdate.FreeBytes
	}
	if err := appupdate.RoomFor(free, m.Archive.Size, k.Beside, dir); err != nil {
		return err
	}
	partial, err := k.Partial()
	if err != nil {
		return &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	}
	defer func() {
		_ = os.RemoveAll(partial) // gone already when it was promoted
		k.RemoveStaging()
	}()

	unpacked, err := s.download(ctx, k, m, partial, progress)
	if err != nil {
		return err
	}
	app, err := k.Adopt(ctx, unpacked, partial, func(ctx context.Context, from, to string) error {
		if out, err := s.run(ctx, "/usr/bin/ditto", from, to); err != nil {
			return fmt.Errorf("ditto: %w: %s", err, out)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.verify(ctx, app, m.Version, s.current); err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		return err
	}
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return k.Promote(partial, appupdate.ReadyUpdate{Version: m.Version, SHA256: m.Archive.SHA256})
}

// download has pkg/updater fetch and unpack m's archive beside the app, and
// gives the unpacked app.
func (s *stager) download(ctx context.Context, k *appupdate.Keep, m update.Manifest, partial string, progress func(int)) (string, error) {
	before, err := k.Stagings()
	if err != nil {
		return "", &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	}
	p := &orchProvider{m: m, client: s.client, keep: k, before: before, partial: partial, progress: progress}
	up := updater.New(quietHost{})
	err = up.Init(updater.Config{CurrentVersion: s.current, Providers: []updater.Provider{p}, Window: updater.WindowNone})
	if err == nil {
		var rel *updater.Release
		if rel, err = up.Check(ctx); err == nil && rel == nil {
			err = errors.New("pkg/updater found no release")
		}
	}
	if err == nil {
		err = up.DownloadAndInstall(ctx)
	}
	// pkg/updater removes its folder on its own failures, not on ours after it.
	if cause := context.Cause(ctx); cause != nil {
		if path := up.DownloadedPath(); path != "" {
			_ = os.RemoveAll(filepath.Dir(path))
		}
		return "", cause
	}
	switch {
	case p.err != nil:
		return "", p.err
	case err != nil && appupdate.DiskError(err):
		return "", &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	case err != nil: // the digest or the unpacking: these bytes will not do
		return "", &appupdate.Failure{Reason: appupdate.ReasonChecksum, Err: err}
	}
	return up.DownloadedPath(), nil
}

// Ready is the kept update: there and newer than the running app, not
// verified.
func (s *stager) Ready() (version, app string, ok bool) {
	k, err := s.keep()
	if s.off() || err != nil {
		return "", "", false
	}
	return k.Ready()
}

// Discard removes the kept update.
func (s *stager) Discard() error {
	if s.off() {
		return nil
	}
	k, err := s.keep()
	if err != nil {
		return err
	}
	return k.Discard()
}

// cleanStale removes what an earlier run left behind.
func (s *stager) cleanStale() error {
	if s.off() {
		return nil
	}
	k, err := s.keep()
	if err != nil {
		return err
	}
	return k.Clean()
}

// orchProvider is one manifest as a source of pkg/updater.
type orchProvider struct {
	m        update.Manifest
	client   *http.Client
	keep     *appupdate.Keep
	before   map[string]bool
	partial  string
	progress func(int)
	// err is what Download failed with, typed: pkg/updater's own says less.
	err error
}

func (p *orchProvider) Name() string { return "orch" }

func (p *orchProvider) Check(_ context.Context, req updater.CheckRequest) (*updater.Release, error) {
	a := p.m.Archive
	if a == nil || !update.Less(req.CurrentVersion, p.m.Version) {
		return nil, nil
	}
	digest, err := hex.DecodeString(a.SHA256)
	if err != nil || len(digest) != 32 {
		// Without a digest pkg/updater would verify nothing.
		return nil, fmt.Errorf("%q is not a sha256", a.SHA256)
	}
	return &updater.Release{
		Version:      p.m.Version,
		Artifact:     updater.Artifact{Filename: "orch.zip", Size: a.Size},
		Verification: &updater.Verification{DigestAlgo: "sha256", Digest: digest},
	}, nil
}

// Download is called once pkg/updater has made its folder. The archive comes
// into the updates folder first, where it is bounded and looked over, and only
// then goes to the unpacking.
func (p *orchProvider) Download(ctx context.Context, _ *updater.Release, dst io.Writer, onProgress func(written, total int64)) error {
	p.err = p.fetch(ctx, dst, onProgress)
	return p.err
}

func (p *orchProvider) fetch(ctx context.Context, dst io.Writer, onProgress func(written, total int64)) error {
	// Recorded before the first byte, so that a crash leaves it known.
	if err := p.keep.RecordStaging(p.before); err != nil {
		return &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	}
	archive := filepath.Join(p.partial, "orch.zip")
	last := -1
	err := appupdate.Download(ctx, p.client, *p.m.Archive, archive, func(written, total int64) {
		onProgress(written, total)
		if percent := int(written * 100 / total); percent != last && p.progress != nil {
			last = percent
			p.progress(percent)
		}
	})
	if err != nil {
		return err
	}
	if err := appupdate.Inspect(archive, appupdate.Unpacked(p.m.Archive.Size)); err != nil {
		return err
	}
	f, err := os.Open(archive) // #nosec G304 -- the file just written
	if err != nil {
		return &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	}
	defer func() { _ = f.Close() }()
	if _, err := io.Copy(dst, f); err != nil {
		return &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	}
	if err := os.Remove(archive); err != nil {
		return &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: err}
	}
	return nil
}

// quietHost gives pkg/updater no events and no window: the app reports the
// download itself.
type quietHost struct{}

func (quietHost) Emit(string, ...any) bool                              { return true }
func (quietHost) OnEvent(string, func(any)) func()                      { return func() {} }
func (quietHost) OpenWindow(updater.WindowOptions) updater.WindowHandle { return nil }
func (quietHost) Quit()                                                 {}
