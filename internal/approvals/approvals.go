// Package approvals is the personal file, ~/.orch/approvals.json: what this
// person approved on this machine (F30). A project may ask for Open Code
// Review, and ~/.orch/hooks.yaml may name a command; neither sends code nor
// runs until it is here.
//
// It is written only by `orch approve` and by the IDE's own window. No MCP
// tool and no HTTP route writes it. That stops accidents and a cloned
// repository's settings, not a hostile agent running as the same user
// (docs/CONFIG.md, *Personal files*).
//
// Reading takes no lock: a write replaces the file in one rename.
package approvals

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

// File is approvals.json.
type File struct {
	// OCR is keyed by ProjectKey.
	OCR map[string]OCR `json:"ocr,omitempty"`
	// Hooks maps a HookHash to when it was approved.
	Hooks map[string]string `json:"hooks,omitempty"`
	// Origins is the local origin a project may be asked at, by ProjectKey.
	Origins map[string]Approved `json:"origins,omitempty"`
	// Judge is keyed by ProjectKey, then by destination.
	Judge map[string]map[string]Judge `json:"judge,omitempty"`
	// ACP is keyed by ProjectKey, then by agent id.
	ACP map[string]map[string]ACP `json:"acp,omitempty"`
	// ACPLeft are the commands the person left unapproved, keyed as ACP.
	ACPLeft map[string]map[string]ACP `json:"acp_left,omitempty"`
	// ACPDecided maps a ProjectKey to the person's last decision there on any
	// ACP agent.
	ACPDecided map[string]string `json:"acp_decided,omitempty"`
}

// Judge is what the judge may be sent to for one project and destination.
type Judge struct {
	Origin string `json:"origin"`
	Model  string `json:"model"`
	URL    string `json:"url"`
	At     string `json:"at"`
}

// JudgeApproved reports whether exactly this is approved for the project's
// destination: another model or address is another receiver of the code.
func (f File) JudgeApproved(key, origin, destination, model, url string) bool {
	e, ok := f.Judge[key][destination]
	return ok && e.Origin == origin && e.Model == model && e.URL == url
}

// ValidJudge refuses a destination orch does not know and a model that could
// not be shown as it is in JudgeSentence.
func ValidJudge(destination, model string) error {
	if !slices.Contains([]string{"openrouter", "typesafe", "own", "9router"}, destination) {
		return fmt.Errorf("verify.judge.destination %q is not one of openrouter, typesafe, own, 9router", destination)
	}
	if !modelID.MatchString(model) {
		return fmt.Errorf("verify.judge.model %q is not a model id", model)
	}
	return nil
}

// makers are the names of the companies a model id starts with.
var makers = map[string]string{"typesafe": "TypeSafe", "perplexity": "Perplexity", "openrouter": "OpenRouter", "oc": "OpenCode"}

// JudgeSentence is what the person approves: everything that is sent, where it
// goes, at which address and to which model, and when that address is not
// encrypted.
func JudgeSentence(destination, model, address string) string {
	to := map[string]string{
		"openrouter": "OpenRouter",
		"typesafe":   "TypeSafe",
		"own":        "your own address",
		"9router":    "your 9router",
	}[destination]
	// Through OpenRouter the company that runs the model receives it too, by
	// the window's rule.
	if destination == "openrouter" {
		if parts := strings.Split(model, "/"); len(parts) > 1 && parts[1] != "" {
			to += " and " + cmp.Or(makers[parts[0]], Printable(parts[0]))
		}
	}
	// 9router's address is not the provider's: who that is comes after it.
	onward := ""
	if destination == "9router" {
		onward = ", which passes them to the provider you connected there"
	}
	said := fmt.Sprintf("The judge will send this project's changes to %s at %s (model %s)%s. "+
		"Each time it can send the whole change, with its file names, the task's title and criteria, and the reviewer's blocking findings.",
		to, Printable(address), model, onward)
	if openAddress(address) {
		said += " That address is not encrypted: others on the network can read what is sent, your key included."
	}
	return said
}

// openAddress reports whether address is http to another computer.
func openAddress(address string) bool {
	u, err := url.Parse(address)
	if err != nil || !strings.EqualFold(u.Scheme, "http") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}

// ApproveJudge writes the approval of the project's destination. e.At is set
// from at.
func ApproveJudge(path, key, destination string, e Judge, at time.Time) error {
	if err := ValidJudge(destination, e.Model); err != nil {
		return err
	}
	if err := Outside(path, key); err != nil {
		return err
	}
	e.At = at.UTC().Format(time.RFC3339)
	return update(path, func(f *File) {
		if f.Judge == nil {
			f.Judge = map[string]map[string]Judge{}
		}
		if f.Judge[key] == nil {
			f.Judge[key] = map[string]Judge{}
		}
		f.Judge[key][destination] = e
	})
}

// RevokeJudge removes the project's approval of destination, of every
// destination when it is "".
func RevokeJudge(path, key, destination string) error {
	return update(path, func(f *File) {
		delete(f.Judge[key], destination)
		if destination == "" || len(f.Judge[key]) == 0 {
			delete(f.Judge, key)
		}
	})
}

// DropJudge removes every project's approval of destination, whose address
// changed.
func DropJudge(path, destination string) error {
	return update(path, func(f *File) {
		for key := range f.Judge {
			delete(f.Judge[key], destination)
			if len(f.Judge[key]) == 0 {
				delete(f.Judge, key)
			}
		}
	})
}

// Judge reports whether this destination, model and address are approved for
// the project, with the origin it has now.
func (r *Reader) Judge(ctx context.Context, destination, model, url string) bool {
	f, key, ok := r.load()
	if !ok || len(f.Judge) == 0 {
		return false
	}
	origin, err := Origin(ctx, key)
	if err != nil {
		r.say(err)
		return false
	}
	return f.JudgeApproved(key, origin, destination, model, url)
}

// Approved names what was approved and when.
type Approved struct {
	ID string `json:"id"`
	At string `json:"at"`
}

// OCR is what Open Code Review may do for one project.
type OCR struct {
	// Origin is Origin's answer for the project, "" without one.
	Origin   string `json:"origin"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	At       string `json:"at"`
}

// OCRApproved reports whether exactly this is approved for the project.
func (f File) OCRApproved(key, origin, provider, model string) bool {
	e, ok := f.OCR[key]
	return ok && e.Origin == origin && e.Provider == provider && e.Model == model
}

// HookApproved reports whether a hook with this HookHash is approved.
func (f File) HookApproved(hash string) bool {
	_, ok := f.Hooks[hash]
	return ok
}

// Dir is the person's own folder, ~/.orch. A HOME that is not absolute is
// refused: the folder would be wherever orch happens to be, a cloned project
// included.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home directory: %w", err)
	}
	if !filepath.IsAbs(home) {
		return "", fmt.Errorf("HOME is not an absolute path (%q)", home)
	}
	return filepath.Join(home, ".orch"), nil
}

// Path is ~/.orch/approvals.json.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "approvals.json"), nil
}

// ReadPrivate reads a file only the person can have written: a regular file,
// theirs, without the permission bits of forbidden, in a folder that is
// theirs and that nobody else can write. All of it is checked here, on the
// file that is read, whoever wrote it. A missing file is fs.ErrNotExist.
func ReadPrivate(path string, forbidden fs.FileMode) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", Printable(path))
	}
	// O_NOFOLLOW and O_NONBLOCK: a symlink or a pipe put there since the
	// Lstat is refused, not followed or waited on.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- the person's own file, checked below
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err = f.Stat()
	if err != nil {
		return nil, err
	}
	switch {
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("%s is not a regular file", Printable(path))
	case !mine(info):
		return nil, fmt.Errorf("%s belongs to another user", Printable(path))
	case info.Mode().Perm()&forbidden != 0:
		if forbidden == 0o022 {
			return nil, fmt.Errorf("%s is writable by group or others (chmod go-w)", Printable(path))
		}
		return nil, fmt.Errorf("%s is open to group or others (chmod 600)", Printable(path))
	}
	if err := checkDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	return io.ReadAll(f)
}

// checkDir refuses a folder in which someone else could replace the file.
func checkDir(dir string) error {
	info, err := os.Stat(dir)
	switch {
	case err != nil:
		return err
	case !mine(info):
		return fmt.Errorf("%s belongs to another user", Printable(dir))
	case info.Mode().Perm()&0o022 != 0:
		return fmt.Errorf("%s is writable by group or others (chmod go-w)", Printable(dir))
	}
	return nil
}

func mine(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int64(st.Uid) == int64(os.Geteuid())
}

// Load reads the file at path. No file approves nothing and is no error; a
// file that cannot be trusted or read approves nothing and says why.
func Load(path string) (File, error) {
	data, err := ReadPrivate(path, 0o077)
	if errors.Is(err, fs.ErrNotExist) {
		return File{}, nil
	}
	if err != nil {
		return File{}, err
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return File{}, fmt.Errorf("%s cannot be read: %w", Printable(path), err)
	}
	return f, nil
}

var (
	providerName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	modelID      = regexp.MustCompile(`^[A-Za-z0-9._:/@-]{1,128}$`)
)

// ValidOCR refuses a provider or a model that could not be shown as it is in
// OCRSentence. Both come from the project's config, so neither may hold a
// space, a control character or a second sentence.
func ValidOCR(provider, model string) error {
	if !providerName.MatchString(provider) {
		return fmt.Errorf("verify.ocr_provider %q is not a provider's name", provider)
	}
	if !modelID.MatchString(model) {
		return fmt.Errorf("verify.review_model %q is not a model id", model)
	}
	return nil
}

// OCRSentence is what the person approves, and what orch says wherever it
// says where the code goes.
func OCRSentence(provider, model string) string {
	to := "OpenRouter"
	if provider != "openrouter" {
		to = "the provider " + provider + " of orch's own OCR settings"
	}
	return fmt.Sprintf("Open Code Review will send this project's code to %s (model %s).", to, model)
}

// ApproveOCR writes the approval of the project with this ProjectKey. e.At is
// set from at.
func ApproveOCR(path, key string, e OCR, at time.Time) error {
	if err := ValidOCR(e.Provider, e.Model); err != nil {
		return err
	}
	if err := Outside(path, key); err != nil {
		return err
	}
	e.At = at.UTC().Format(time.RFC3339)
	return update(path, func(f *File) {
		if f.OCR == nil {
			f.OCR = map[string]OCR{}
		}
		f.OCR[key] = e
	})
}

// ApproveOrigin writes the approval of the origin named id for the project with
// this ProjectKey.
func ApproveOrigin(path, key, id string, at time.Time) error {
	if err := Outside(path, key); err != nil {
		return err
	}
	return update(path, func(f *File) {
		if f.Origins == nil {
			f.Origins = map[string]Approved{}
		}
		f.Origins[key] = Approved{ID: id, At: at.UTC().Format(time.RFC3339)}
	})
}

// ApproveHooks writes the approval of these HookHashes. root is where it is
// asked from (OutsideEnclosing).
func ApproveHooks(path, root string, hashes []string, at time.Time) error {
	if err := OutsideEnclosing(path, root); err != nil {
		return err
	}
	return update(path, func(f *File) {
		if f.Hooks == nil {
			f.Hooks = map[string]string{}
		}
		for _, h := range hashes {
			f.Hooks[h] = at.UTC().Format(time.RFC3339)
		}
	})
}

// OutsideEnclosing is Outside for the project that holds root, which may be a
// folder inside it: a run of that project would not count a file of the
// project's. The hooks are no project's, so with no project at or above root
// there is nothing to be inside of, the home folder included.
func OutsideEnclosing(path, root string) error {
	dir, err := Enclosing(root)
	if err != nil || dir == "" {
		return err
	}
	return Outside(path, dir)
}

// Enclosing is the folder of the project that holds root, "" when there is
// none.
func Enclosing(root string) (string, error) {
	dir, err := ProjectKey(root)
	if err != nil {
		return "", err
	}
	for !isProject(dir) {
		if dir == filepath.Dir(dir) {
			return "", nil
		}
		dir = filepath.Dir(dir)
	}
	return dir, nil
}

// isProject reports whether root holds an orch project. The home folder, where
// a person runs `orch approve hooks` from, holds ~/.orch and is not one.
func isProject(root string) bool {
	for _, name := range []string{"tasks.json", ".orchestrator"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			return true
		}
	}
	return false
}

// update changes the file. A file that cannot be trusted is left as it is:
// overwriting it would take over whatever it holds.
func update(path string, change func(*File)) error {
	return Replace(path, func() ([]byte, error) {
		f, err := Load(path)
		if err != nil {
			return nil, err
		}
		change(&f)
		return json.MarshalIndent(f, "", "  ")
	})
}

// Replace writes what content returns, and a newline, over the file at path
// in one rename, mode 0600, in a folder only the person can write.
func Replace(path string, content func() ([]byte, error)) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := checkDir(dir); err != nil {
		return err
	}
	// Two writers at once would each write what it read: the second waits.
	// The lock is the folder's own, so it leaves no file, and reading never
	// asks for it.
	lock, err := os.Open(dir) // #nosec G304 -- the person's own folder
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }() // closing releases it
	//nolint:gosec // a file descriptor fits in an int
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock %s: %w", Printable(dir), err)
	}
	data, err := content()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".orch-*") // 0600
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	_, err = tmp.Write(append(data, '\n'))
	if err = errors.Join(err, tmp.Chmod(0o600), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ProjectKey names a project in the file: its root, absolute and with
// symlinks resolved. Another clone, or the same one moved, is another
// project.
func ProjectKey(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// Origin is the URL of root's origin remote without user or password, ""
// when there is none. An error means git could not say, which approves
// nothing.
func Origin(ctx context.Context, root string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", root, "config", "--get", "remote.origin.url") // #nosec G204 -- fixed git arguments; root is the project root
	// GIT_DIR, GIT_CONFIG and their like, exported by a git hook or set on
	// purpose, would answer for another repository than root's.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_")
	})
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the origin of %s: %w", Printable(root), err)
	}
	return scrubOrigin(strings.TrimSpace(string(out))), nil
}

var (
	// A path with none of the characters a credential is written with.
	originPath = regexp.MustCompile(`^[\p{L}\p{M}\p{N} ._~+/-]*$`)
	originHost = regexp.MustCompile(`^([A-Za-z0-9._-]+|\[[0-9A-Fa-f:.]+\])(:[0-9]+)?$`)
	// [user@]host:path. The user part is dropped, and holds no ':'.
	scpOrigin = regexp.MustCompile(`^(?:[^@:/\s]+@)?([A-Za-z0-9._-]+|\[[0-9A-Fa-f:.]+\]):([^:@]*)$`)
)

// scrubOrigin is the origin as it is stored and printed. Only the forms read
// for sure stay readable: an http, https, ssh, git or file URL with its user
// part removed, scp-like host:path, and a local path. Anything else (a remote
// helper's "name::address", a mistyped URL, a query) may hold a credential
// anywhere, so what is kept of it is a digest.
func scrubOrigin(raw string) string {
	if raw == "" {
		return ""
	}
	if readable, ok := readOrigin(raw); ok {
		return readable
	}
	sum := sha256.Sum256([]byte(raw))
	return "address not shown, sha256:" + hex.EncodeToString(sum[:])
}

func readOrigin(raw string) (string, bool) {
	if scheme, _, isURL := strings.Cut(raw, "://"); isURL {
		if !slices.Contains([]string{"http", "https", "ssh", "git", "file"}, strings.ToLower(scheme)) {
			return "", false
		}
		u, err := url.Parse(raw)
		if err != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
			u.Host != "" && !originHost.MatchString(u.Host) || !originPath.MatchString(u.Path) {
			return "", false
		}
		u.User = nil
		return u.String(), true
	}
	if m := scpOrigin.FindStringSubmatch(raw); m != nil {
		// "https:/host" is a URL with a slash missing, not a host.
		switch strings.ToLower(m[1]) {
		case "http", "https", "ssh", "git", "file":
			return "", false
		}
		return m[1] + ":" + m[2], originPath.MatchString(m[2])
	}
	return raw, originPath.MatchString(raw) && !strings.HasPrefix(raw, "//")
}

// visible reports whether r shows on a terminal as what it is. Of the spaces
// only the plain one counts: the others, and the letters and symbols that are
// drawn blank, would hide where a word ends.
func visible(r rune) bool {
	const blankBraille = 0x2800
	return r == ' ' || unicode.IsGraphic(r) && !unicode.IsSpace(r) && r != blankBraille &&
		!unicode.In(r, unicode.Zs, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// Printable is s as it can be put on a terminal: as it is when every
// character is visible, else quoted in ASCII with the others escaped.
func Printable(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return !visible(r) }) < 0 {
		return s
	}
	return strconv.QuoteToASCII(s)
}

// HookHash is what a hook's approval is for: its events, argv and timeout,
// and the content of every argv element that is an absolute path to a file.
// A script named by a relative path, and the files a script calls, are not
// covered.
func HookHash(events, command []string, timeoutS int) (string, error) {
	type content struct {
		Arg int    `json:"arg"`
		Sum string `json:"sha256"`
	}
	var files []content
	for i, arg := range command {
		sum, isFile, err := fileSum(arg)
		if err != nil {
			return "", err
		}
		if isFile {
			files = append(files, content{Arg: i, Sum: sum})
		}
	}
	data, err := json.Marshal(struct {
		Events   []string  `json:"events"`
		Command  []string  `json:"command"`
		TimeoutS int       `json:"timeout_s"`
		Files    []content `json:"files"`
	}{events, command, timeoutS, files})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// HookFiles are the elements of command whose content HookHash covers.
func HookFiles(command []string) []string {
	var out []string
	for _, arg := range command {
		if info, err := os.Stat(arg); filepath.IsAbs(arg) && err == nil && info.Mode().IsRegular() {
			out = append(out, arg)
		}
	}
	return out
}

// fileSum is the digest of the file at path; isFile is false for an argument
// that is not an absolute path to a regular file. A file that is there and
// cannot be read is an error.
func fileSum(path string) (sum string, isFile bool, err error) {
	if !filepath.IsAbs(path) {
		return "", false, nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ENAMETOOLONG) {
		return "", false, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return "", false, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) // #nosec G304 -- a path the person wrote in hooks.yaml
	if err != nil {
		return "", false, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(h.Sum(nil)), true, nil
}

// Reader answers, during a run, whether something is approved. It reads the
// file at every question, so an approval given or taken back counts at once,
// and says each reason for approving nothing once.
type Reader struct {
	path, root string
	warn       func(string)

	mu   sync.Mutex
	said map[string]bool
}

// NewReader reads the file at path (Path) for the project at root. warn, nil
// for none, gets each reason once.
func NewReader(path, root string, warn func(string)) *Reader {
	return &Reader{path: path, root: root, warn: warn, said: map[string]bool{}}
}

func (r *Reader) say(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if msg := err.Error(); r.warn != nil && !r.said[msg] {
		r.said[msg] = true
		r.warn(msg)
	}
}

// load is the file, and the project's key.
func (r *Reader) load() (File, string, bool) {
	key, err := ProjectKey(r.root)
	if err == nil {
		err = Outside(r.path, key)
	}
	var f File
	if err == nil {
		f, err = Load(r.path)
	}
	if err != nil {
		r.say(err)
		return File{}, "", false
	}
	return f, key, true
}

// Outside refuses a personal file that is inside the project with this key:
// it would be the project's, not the person's (a CI that sets HOME to the
// checkout). Folders are compared as files, not as text, so another spelling
// of one is the same one; those not there yet are judged by where they would
// be.
func Outside(path, key string) error {
	project, err := os.Stat(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dir, rest := filepath.Dir(path), []string{}
	for {
		real, err := filepath.EvalSymlinks(dir)
		if err == nil {
			dir = filepath.Join(append([]string{real}, rest...)...)
			break
		}
		if !errors.Is(err, fs.ErrNotExist) || dir == filepath.Dir(dir) {
			return err
		}
		rest = append([]string{filepath.Base(dir)}, rest...)
		dir = filepath.Dir(dir)
	}
	for {
		info, err := os.Stat(dir)
		switch {
		case err == nil && os.SameFile(info, project):
			return fmt.Errorf("%s is inside the project at %s, so it approves nothing", Printable(path), Printable(key))
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return err
		case dir == filepath.Dir(dir):
			return nil
		}
		dir = filepath.Dir(dir)
	}
}

// OCR reports whether this provider and model are approved for the project,
// with the origin it has now.
func (r *Reader) OCR(ctx context.Context, provider, model string) bool {
	f, key, ok := r.load()
	if !ok || len(f.OCR) == 0 {
		return false
	}
	origin, err := Origin(ctx, key)
	if err != nil {
		r.say(err)
		return false
	}
	return f.OCRApproved(key, origin, provider, model)
}

// Hook reports whether a hook with this HookHash is approved.
func (r *Reader) Hook(hash string) bool {
	f, _, ok := r.load()
	return ok && f.HookApproved(hash)
}
