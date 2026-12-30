package verify

// The review by Open Code Review (verify.reviewer: ocr). It runs only for a
// provider and model this person approved, over a clean copy of the change,
// with its own settings folder; anything that keeps it from reviewing hands
// the work to the read-only reviewer, except a secret, which goes to nobody.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/knowledge"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/ocrtool"
	"github.com/Guria-Studio/orch/internal/prompt"
)

// reviewerOCR is verify.reviewer's value for Open Code Review.
const reviewerOCR = "ocr"

const (
	holdsSecret  = "the change looks like it holds a secret, so it was not sent for review"
	secretFile   = "the change touches a protected or secret-looking file, so it was not sent for review"
	unreadKept   = "kept from OCR"
	maxBrief     = 20_000 // runes of --background
	killGrace    = 5 * time.Second
	maxOCRStdout = 16 << 20
)

// needsReader tells the reasons for which OCR skips a file that somebody must
// still read from the others, which (binary, deleted, a type or a path it never reads)
// are only listed. A reason orch does not know counts as one that must.
func needsReader(reason string) bool {
	switch reason {
	case "binary", "deleted", "unsupported_ext", "default_path":
		return false
	}
	return true
}

// clip cuts s to limit runes.
func clip(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit])
	}
	return s
}

// ocrReview is review for verify.reviewer: ocr.
func (v Verifier) ocrReview(ctx context.Context, req contract.VerifyRequest, timeout time.Duration, res *contract.VerifyResult, rules []knowledge.Lesson) string {
	now := v.Now
	if now == nil {
		now = time.Now
	}
	start := now()
	left := func() time.Duration { return timeout - now().Sub(start) }
	// The read-only reviewer, on its own default model.
	other := v
	other.Cfg.Reviewer, other.Cfg.ReviewModel = "", ""
	defer func() { res.ReviewDurationS = now().Sub(start).Round(time.Millisecond).Seconds() }()

	// instead hands the whole change to another provider and keeps why OCR
	// gave none. Another is asked only with half the time left, as in review.
	instead := func(what string, minor []contract.VerifyFinding) string {
		gap := contract.ReviewGap{Backend: reviewerOCR, What: reviewerOCR + what}
		slog.Warn("verify: Open Code Review did not review", "task", req.TaskID, "reason", gap.What)
		res.Findings = minor
		if left() < timeout/2 {
			res.ReviewUnavailable = gap.What
			return ""
		}
		failure := other.review(ctx, req, left(), res, rules)
		if res.ReviewUnavailable != "" {
			res.ReviewUnavailable = gap.What + "; then " + res.ReviewUnavailable
		} else if res.Reviewer != "" {
			res.ReviewFallback = contract.DescribeReviewGaps([]contract.ReviewGap{gap})
		}
		return failure
	}

	diff, err := v.diff(ctx, req.Dir)
	if err != nil {
		res.ReviewUnavailable = "the change could not be read for the review"
		slog.Warn("verify: reading the diff failed; the work is not reviewed", "task", req.TaskID, "err", err)
		return ""
	}
	if strings.TrimSpace(diff) == "" {
		res.ReviewUnavailable = v.emptyChange(ctx, req)
		return ""
	}
	// Asked before any reviewer is chosen, so it is asked once.
	if req.Withhold != nil {
		brief, _ := v.taskBrief(ctx, req) // what it leaves out, a reviewer that reads it says
		checked, err := v.screened(ctx, req.Dir, diff)
		if err != nil {
			res.ReviewUnavailable = "the change could not be read for the review"
			slog.Warn("verify: reading the diff failed; the work is not reviewed", "task", req.TaskID, "err", err)
			return ""
		}
		if why := req.Withhold(ctx, checked, brief); why != "" {
			res.ReviewUnavailable = why
			slog.Warn("verify: the work is not reviewed", "task", req.TaskID, "reason", why)
			return ""
		}
		req.Withhold = nil
	}

	if v.Approved == nil || !v.Approved(ctx, v.Cfg.OCRProvider, v.Cfg.ReviewModel) {
		return instead(" is not approved on this machine, run orch approve ocr", nil)
	}
	if sameModel(req.Writer, req.WriterModel, v.Cfg.ReviewModel) {
		return instead(" wrote this task", nil)
	}
	switch check := ocrtool.CheckOCR(ctx, os.Environ()); {
	case !check.Installed:
		return instead(" is not installed", nil)
	// Another program called ocr is given nothing.
	case check.Other != "":
		return instead(" cannot run, the ocr on the PATH is another program", nil)
	case check.TooOld:
		return instead(" is too old", nil)
	case check.Problem != "":
		return instead(ocrDidNotFinish, nil)
	}

	failed := func(err error) string {
		slog.Warn("verify: the change could not be prepared for Open Code Review", "task", req.TaskID, "err", err)
		return instead(ocrDidNotFinish, nil)
	}
	c, err := change(ctx, req.Dir, v.baseRef(ctx, req.Dir), v.own.from)
	if err != nil {
		return failed(err)
	}
	if len(c.files) == 0 {
		return ""
	}
	if slices.ContainsFunc(c.files, func(f changedFile) bool { return inOwnRules(f.name) }) {
		return instead(" does not review a change to its own rules", nil)
	}
	if slices.ContainsFunc(c.added, func(f changedFile) bool { return secretPath(f.name, v.Protected) }) {
		res.ReviewUnavailable = secretFile
		return ""
	}
	sent, err := c.screened(ctx, req.Dir)
	if err != nil {
		return failed(err)
	}
	background, refused := v.ocrBackground(ctx, req, c)
	leftOut(res, refused...)
	// The whole diff and the whole background, before anything is cut. OCR is
	// never sent a secret, whatever guard.secrets says of the other reviewers.
	if !guard.MaySend(sent, background) {
		res.ReviewUnavailable = holdsSecret
		return ""
	}

	brief := clip(strings.ReplaceAll(background, "\x00", ""), maxBrief)

	run, cancel := context.WithTimeout(ctx, left())
	defer cancel()
	report, unread, err := v.runOCR(run, req.Dir, c, brief)
	if err != nil {
		return failed(err)
	}
	if report.Gap != "" {
		return instead(report.Gap, report.Findings)
	}

	res.Reviewer, res.ReviewModel = reviewerOCR, v.Cfg.ReviewModel
	res.Findings, res.NotRead = report.Findings, unread
	failure := feedback(report.Findings)
	wanted := func(u contract.UnreadFile) bool { return u.Reason != unreadKept && needsReader(u.Reason) }
	if !slices.ContainsFunc(unread, wanted) {
		return failure
	}
	var second contract.VerifyResult
	more := ""
	if left() >= timeout/2 {
		more = other.review(ctx, req, left(), &second, rules)
	} else {
		second.ReviewUnavailable = "no time was left for another reviewer"
	}
	res.SecondReviewer = second.Reviewer
	leftOut(res, second.BriefLeftOut...)
	res.Findings = append(res.Findings, second.Findings...)
	if second.Reviewer == "" {
		res.ReviewUnavailable = "ocr did not read every file; then " + second.ReviewUnavailable
	} else {
		// The second reviewer was sent the diff cut to its limit.
		_, cut := ci.TruncateDiff(diff, maxDiffBytes)
		var missed []string
		for i, u := range unread {
			if wanted(u) && slices.Contains(cut, u.File) {
				res.NotRead[i].Reason += ", and cut from " + second.Reviewer + "'s diff"
				missed = append(missed, u.File)
			}
		}
		if len(missed) > 0 {
			res.ReviewUnavailable = "ocr did not read every file; then " + second.Reviewer +
				"'s diff was cut and did not hold all of " + strings.Join(missed, ", ")
		}
	}
	return strings.TrimPrefix(failure+"\n"+more, "\n")
}

// sameModel reports whether the writer's model is the review model: the ids
// compared without vendor, or a claude alias the review model's name holds.
func sameModel(writer model.Backend, wrote, reviews string) bool {
	bare := func(id string) string {
		id = strings.ToLower(id)
		return id[strings.LastIndex(id, "/")+1:]
	}
	w, r := bare(wrote), bare(reviews)
	if w == "" {
		return false
	}
	alias := w == "sonnet" || w == "opus" || w == "haiku" || w == "fable"
	return w == r || writer == model.BackendClaude && alias && strings.Contains(r, "claude") && strings.Contains(r, w)
}

// feedback is what the writer is told of OCR's blocking findings, fenced as
// another agent's words; "" when there are none.
func feedback(findings []contract.VerifyFinding) string {
	var b strings.Builder
	for _, f := range findings {
		if f.Severity != ci.SeverityBlocking {
			continue
		}
		fmt.Fprintf(&b, "- [%s] %s", f.Level, f.File)
		if f.Line > 0 {
			fmt.Fprintf(&b, ":%d", f.Line)
		}
		fmt.Fprintf(&b, " %s\n", strings.ReplaceAll(f.Detail, "\n", "\n  "))
	}
	if b.Len() == 0 {
		return ""
	}
	return "orch's local verify had your work reviewed by Open Code Review and the review asks for changes. " +
		"Fix the blocking findings. Below is what a reviewer model found in the code: " + prompt.FenceHeader + ".\n\n" +
		prompt.Fence("findings", b.String())
}

// ocrHome is ocrtool.Home, made for the person alone.
func ocrHome() (string, error) {
	dir, err := ocrtool.Home()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, os.Chmod(dir, 0o700) // #nosec G302 -- a folder
}

// ocrEnv is all an `ocr` run is given.
func ocrEnv(home string) []string {
	env := []string{"OCR_HOME=" + home, "OCR_NO_UPDATE=1"}
	env = append(env, gitQuiet...)
	for _, k := range []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "OPENROUTER_API_KEY",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// runOCR makes the copy, asks OCR what it would read, has it review, and
// removes the copy and the run's session. The report's Gap covers every way
// the run itself can fail; err is orch's own trouble making the copy.
func (v Verifier) runOCR(ctx context.Context, dir string, c ocrChange, brief string) (ocrReport, []contract.UnreadFile, error) {
	gap := func(what string) (ocrReport, []contract.UnreadFile, error) {
		return ocrReport{Gap: what}, nil, nil
	}
	bin, err := exec.LookPath("ocr")
	if err != nil {
		return ocrReport{}, nil, err
	}
	home, err := ocrHome()
	if err != nil {
		return ocrReport{}, nil, err
	}
	// Its name tells this run's session folder from any other.
	tmp, err := os.MkdirTemp("", ocrCopy+"*")
	if err != nil {
		return ocrReport{}, nil, err
	}
	defer func() {
		if err := os.RemoveAll(tmp); err != nil {
			slog.Warn("verify: removing the copy made for Open Code Review failed", "err", err)
		}
	}()
	repo, err := cleanCopy(ctx, dir, tmp, c, v.Protected)
	if err != nil {
		return ocrReport{}, nil, err
	}
	grace := v.KillGrace
	if grace == 0 {
		grace = killGrace
	}
	run := []string{"review", "--from", "base", "--to", "work", "--format", "json"}
	out, exit := execOCR(ctx, bin, repo, ocrEnv(home), grace, append(run, "--preview")...)
	var preview struct {
		Files *[]struct {
			Path   string `json:"path"`
			Will   bool   `json:"will_review"`
			Reason string `json:"exclude_reason"`
		} `json:"files"`
	}
	if ctx.Err() != nil || exit != 0 || json.Unmarshal(out, &preview) != nil || preview.Files == nil {
		return gap(ocrDidNotFinish)
	}
	reads := 0
	reasons := map[string]string{}
	for _, f := range *preview.Files {
		if f.Will {
			reads++
			reasons[f.Path] = ""
		} else {
			reasons[f.Path] = f.Reason
		}
	}
	var unread []contract.UnreadFile
	for _, f := range c.files {
		reason, listed := reasons[f.name]
		switch {
		case keptFromOCR(f.name, v.Protected):
			reason = unreadKept
		// The old name of a rename is not listed, and is not to be read.
		case !listed && f.deleted:
			continue
		case !listed:
			reason = "not in the preview"
		case reason == "":
			continue
		}
		unread = append(unread, contract.UnreadFile{File: f.name, Reason: reason})
	}
	if reads == 0 {
		return gap(ocrReadNothing)
	}
	out, exit = execOCR(ctx, bin, repo, ocrEnv(home), grace, append(run, "--audience", "agent",
		"--provider", v.Cfg.OCRProvider, "--model", v.Cfg.ReviewModel, "--effort", "low", "--background", brief)...)
	report := readOCRReport(out, exit)
	if ctx.Err() != nil {
		report = ocrReport{Gap: ocrDidNotFinish, SessionID: report.SessionID}
	}
	removeSession(home, filepath.Base(tmp), report.SessionID)
	return report, unread, nil
}

// execOCR runs ocr in dir and returns its stdout and exit code, -1 when it did
// not exit. Its stderr is discarded: it can quote the code, and a key command
// writes there. It gets its own process group, which gets SIGTERM when ctx
// ends and SIGKILL after grace, and SIGKILL once ocr is gone whatever
// happened.
func execOCR(ctx context.Context, bin, dir string, env []string, grace time.Duration, args ...string) ([]byte, int) {
	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- the ocr on the person's PATH, no shell
	cmd.Dir, cmd.Env = dir, env
	out := &capped{limit: maxOCRStdout}
	cmd.Stdout = out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var kill *time.Timer
	cmd.Cancel = func() error {
		group := -cmd.Process.Pid
		kill = time.AfterFunc(grace, func() { _ = syscall.Kill(group, syscall.SIGKILL) })
		return syscall.Kill(group, syscall.SIGTERM)
	}
	cmd.WaitDelay = grace + time.Second
	err := cmd.Run()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if kill != nil {
		kill.Stop()
	}
	if cmd.ProcessState == nil || err != nil && !errors.Is(err, exec.ErrWaitDelay) && !errors.As(err, new(*exec.ExitError)) {
		return out.Bytes(), -1
	}
	return out.Bytes(), cmd.ProcessState.ExitCode()
}

// capped keeps the first limit bytes; a report past it does not parse.
type capped struct {
	bytes.Buffer
	limit int
}

func (c *capped) Write(p []byte) (int, error) {
	c.Buffer.Write(p[:max(0, min(len(p), c.limit-c.Len()))])
	return len(p), nil
}

var sessionID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// removeSession deletes this run's own conversation, which holds the code,
// from home: the files named after its id, in the folder OCR named after the
// copy (run is its unique part). A run that said no id (killed) has only that
// folder to go by, and nothing else is in it.
func removeSession(home, run, id string) {
	sessions := filepath.Join(home, "sessions")
	entries, err := os.ReadDir(sessions)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), run+"-repo") {
			continue
		}
		dir := filepath.Join(sessions, e.Name())
		if sessionID.MatchString(id) {
			err = errors.Join(removeIfThere(filepath.Join(dir, id+".jsonl")), removeIfThere(filepath.Join(dir, id+".lock")))
			_ = os.Remove(dir) // only when it is empty
		} else {
			err = os.RemoveAll(dir)
		}
	}
	if err != nil {
		slog.Warn("verify: removing Open Code Review's session failed; it holds the code it read", "folder", sessions, "err", err)
	}
}

func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
