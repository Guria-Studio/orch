package appupdate

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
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
// special file (the app has none), an AppleDouble file, a name twice, a mode that would keep its
// owner from reading or removing it or that lets anyone else write it, or a
// program (CFBundleExecutable) that is not there for its owner to run.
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
	var plist *zip.File
	runnable := map[string]bool{}
	for _, f := range zr.File {
		name := strings.TrimSuffix(f.Name, "/")
		top, _, _ := strings.Cut(name, "/")
		if top != AppName || path.Clean(name) != name || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\\x00") {
			return refuse("holds %q, which is not inside %s", f.Name, AppName)
		}
		// Names that differ only by Unicode normalization or by folding
		// beyond lower case are not seen as one: it would take a dependency,
		// and codesign checks the tree as it was unpacked.
		if key := strings.ToLower(name); seen[key] {
			return refuse("holds %q twice", name)
		} else {
			seen[key] = true
		}
		// Neither is part of what was signed: codesign would refuse the app.
		for _, part := range strings.Split(name, "/") {
			if part == "__MACOSX" || strings.HasPrefix(part, "._") {
				return refuse("holds %q, an AppleDouble file", name)
			}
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
		if perm := mode.Perm(); perm&0o022 != 0 {
			return refuse("holds %q, which others may write (mode %v)", name, perm)
		}
		runnable[name] = mode.IsRegular() && mode.Perm()&0o100 != 0
		if f.UncompressedSize64 > uint64(limit)-total { // #nosec G115 -- limit is positive
			return refuse("unpacks to more than %d bytes", limit)
		}
		total += f.UncompressedSize64
		if name == AppName+"/Contents/Info.plist" && mode.IsRegular() {
			plist = f
		}
	}
	if plist == nil {
		return refuse("holds no app")
	}
	program, err := executableName(plist)
	if err != nil {
		return refuse("has an Info.plist that names no program: %v", err)
	}
	if !runnable[AppName+"/Contents/MacOS/"+program] {
		return refuse("holds no program %q its owner can run", program)
	}
	return nil
}

// maxPlist bounds the Info.plist read; the app's is about 1 KiB.
const maxPlist = 1 << 20

// executableName is CFBundleExecutable in the top dictionary of an XML
// property list, the form the app's is built and signed in.
func executableName(f *zip.File) (string, error) {
	r, err := f.Open()
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	d := xml.NewDecoder(io.LimitReader(r, maxPlist))
	// depth 2 is inside <plist><dict>.
	depth, key := 0, ""
	for {
		tok, err := d.Token()
		if err != nil {
			return "", fmt.Errorf("no CFBundleExecutable: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			depth--
		case xml.StartElement:
			if depth != 2 {
				depth++
				continue
			}
			var text string
			switch {
			case t.Name.Local == "key":
				if err := d.DecodeElement(&key, &t); err != nil {
					return "", err
				}
			case key == "CFBundleExecutable" && t.Name.Local == "string":
				if err := d.DecodeElement(&text, &t); err != nil {
					return "", err
				}
				if text == "" || text != path.Base(text) || text == "." || text == ".." {
					return "", fmt.Errorf("CFBundleExecutable is %q", text)
				}
				return text, nil
			default:
				key = ""
				if err := d.Skip(); err != nil {
					return "", err
				}
			}
		}
	}
}
