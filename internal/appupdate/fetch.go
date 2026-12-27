package appupdate

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/update"
)

// downloads is where an app archive may be asked for.
const downloads = "https://github.com/" + update.Repo + "/releases/download/"

const (
	maxArchiveRedirects = 5
	// maxUnpacked bounds the unpacked app whatever room there is.
	maxUnpacked int64 = 2 << 30
	maxEntries        = 10_000
)

// stall ends a download that stopped giving bytes; a whole-download time
// limit would fail a slow line.
var stall = 2 * time.Minute

// Unpacked is the most the app in an archive of size bytes may take on disk:
// what the free space asked for leaves once the two copies of the archive are
// written.
func Unpacked(size int64) int64 { return min(NeedBytes(size)-2*size, maxUnpacked) }

// Download streams the archive a to a new file at dst and checks its size and
// digest. It writes at most a.Size bytes. On error dst may be left, partial.
func Download(ctx context.Context, client *http.Client, a update.Archive, dst string, progress func(written, total int64)) error {
	if !strings.HasPrefix(a.URL, downloads) {
		return failure(ReasonChecksum, fmt.Errorf("%q is not a download of this project", a.URL))
	}
	want, err := hex.DecodeString(a.SHA256)
	if err != nil || len(want) != sha256.Size || a.Size <= 0 {
		return failure(ReasonChecksum, errors.New("the manifest names no usable digest and size"))
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	quiet := time.AfterFunc(stall, func() { cancel(errors.New("the download stopped")) })
	defer quiet.Stop()
	// network is a failure to read, unless it is ours to cancel.
	network := func(err error) error {
		if cause := context.Cause(ctx); errors.Is(cause, ErrCancelled) || errors.Is(cause, context.Canceled) {
			return cause
		}
		return failure(ReasonNetwork, err)
	}

	httpc := http.Client{}
	if client != nil {
		httpc = *client // a copy: the redirect rule is not the caller's
	}
	httpc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxArchiveRedirects {
			return errors.New("too many redirects")
		}
		h := req.URL.Host
		if req.URL.Scheme != "https" || h != "github.com" && !strings.HasSuffix(h, ".githubusercontent.com") {
			return fmt.Errorf("refusing a redirect to %s://%s", req.URL.Scheme, h)
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return failure(ReasonChecksum, err)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return network(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return network(fmt.Errorf("HTTP %d", resp.StatusCode))
	}
	tooLong := failure(ReasonChecksum, fmt.Errorf("the download is over the %d bytes of the manifest", a.Size))
	if resp.ContentLength > a.Size {
		return tooLong
	}

	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- a name in the updates folder
	if err != nil {
		return failure(ReasonDisk, err)
	}
	defer func() { _ = f.Close() }()
	hash := sha256.New()
	buf := make([]byte, 128<<10)
	var written int64
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			quiet.Reset(stall)
			if int64(n) > a.Size-written {
				return tooLong
			}
			if _, err := f.Write(buf[:n]); err != nil {
				return failure(ReasonDisk, err)
			}
			_, _ = hash.Write(buf[:n])
			written += int64(n)
			progress(written, a.Size)
		}
		if ctx.Err() != nil {
			return network(context.Cause(ctx))
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return network(readErr)
		}
	}
	if written < a.Size {
		return network(fmt.Errorf("the download ended after %d of %d bytes", written, a.Size))
	}
	if got := hex.EncodeToString(hash.Sum(nil)); !strings.EqualFold(got, a.SHA256) {
		return failure(ReasonChecksum, fmt.Errorf("sha256 %s, the manifest says %s", got, a.SHA256))
	}
	if err := f.Close(); err != nil {
		return failure(ReasonDisk, err)
	}
	return nil
}

// Inspect refuses, before anything is unpacked, an archive that is not one
// plain orch.app of at most limit bytes: a path that leaves it, any link or
// special file (the app has none), a name twice, or a mode that would keep
// its owner from reading or removing it.
func Inspect(archive string, limit int64) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return failure(ReasonChecksum, fmt.Errorf("reading the archive: %w", err))
	}
	defer func() { _ = zr.Close() }()
	refuse := func(format string, args ...any) error {
		return failure(ReasonChecksum, fmt.Errorf("the archive "+format, args...))
	}
	if len(zr.File) > maxEntries {
		return refuse("has %d entries", len(zr.File))
	}
	seen := map[string]bool{}
	var total uint64
	plist := false
	for _, f := range zr.File {
		name := strings.TrimSuffix(f.Name, "/")
		top, _, _ := strings.Cut(name, "/")
		if top != AppName || path.Clean(name) != name || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\\x00") {
			return refuse("holds %q, which is not inside %s", f.Name, AppName)
		}
		if key := strings.ToLower(name); seen[key] {
			return refuse("holds %q twice", name)
		} else {
			seen[key] = true
		}
		mode := f.Mode()
		need := os.FileMode(0o400)
		switch {
		case mode.IsDir():
			need = 0o700
		case !mode.IsRegular():
			return refuse("holds %q, a link or a special file", name)
		}
		if perm := mode.Perm(); perm != 0 && perm&need != need {
			return refuse("holds %q with mode %v", name, perm)
		}
		if f.UncompressedSize64 > uint64(limit)-total { // #nosec G115 -- limit is positive
			return refuse("unpacks to more than %d bytes", limit)
		}
		total += f.UncompressedSize64
		plist = plist || name == AppName+"/Contents/Info.plist" && mode.IsRegular()
	}
	if !plist {
		return refuse("holds no app")
	}
	return nil
}
