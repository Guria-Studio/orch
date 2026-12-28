package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/ocrtool"
	"github.com/Guria-Studio/orch/internal/router"
)

// CheckReviewer warns when verify's review cannot happen for some task
// (#624): no installed provider but the one that wrote a task is left to
// review it, and the work merges unreviewed; or verify.reviewer names a CLI
// that is not installed, and another reviews in its place (#1002). It knows
// what is installed, nothing more: a provider that is over its budget or turns
// orch away is found out when it is asked. writers are the backends the
// project's tasks route to; onPath says whether a CLI is installed.
func CheckReviewer(cfg config.Config, writers []string, onPath func(string) bool) Check {
	const name = "verify.reviewer"
	if !cfg.Verify.Enabled || !cfg.Verify.Review {
		return Check{Name: name, Status: StatusSkip, Detail: "verify.review is off: no review to make"}
	}
	var missing, installed []string
	for _, b := range ci.ReviewBackends {
		if onPath(string(b)) {
			installed = append(installed, string(b))
		} else {
			missing = append(missing, string(b))
		}
	}
	configured := cfg.Verify.Reviewer
	configuredMissing := configured != "" && !slices.Contains(installed, configured)
	// A name orch never reviews with, whether or not it is installed (#1069).
	unsupported := configured != "" && !slices.Contains(ci.ReviewBackends, model.Backend(configured))
	// Per writer, as verify picks: the configured reviewer unless it wrote
	// the task (#539) or is not installed, else another installed one.
	var covered, replaced, uncovered []string
	for _, w := range writers {
		switch r := reviewerFor(configured, w, installed); {
		case r == "":
			uncovered = append(uncovered, w+"'s tasks")
		case configuredMissing:
			replaced = append(replaced, w+"'s tasks by "+r)
		default:
			covered = append(covered, w+"'s tasks by "+r)
		}
	}
	var detail, fix []string
	if configuredMissing {
		d := "verify.reviewer is " + configured + ", which is not installed"
		f := "Install " + configured + ", or "
		if unsupported {
			d = "verify.reviewer is " + configured + ", which orch cannot review with (it reviews only with " +
				reviewerNames() + ", run read-only)"
			f = "Set verify.reviewer to " + reviewerNames() + ", or "
		}
		switch {
		case len(replaced) > 0:
			d += ": another provider reviews in its place (" + strings.Join(replaced, ", ") + ")"
		case len(uncovered) > 0: // said below
		case len(installed) > 0:
			d += ": " + installed[0] + " reviews in its place, or the next installed one for a task it wrote"
		default:
			d += ": no installed provider can review in its place"
		}
		detail = append(detail, d)
		f += "leave verify.reviewer empty and orch picks an installed provider that did not write the task"
		if len(installed) > 0 {
			f += " (installed: " + strings.Join(installed, ", ") + ")"
		}
		fix = append(fix, f+".")
	}
	if len(uncovered) > 0 {
		detail = append(detail, "no installed provider but the one that wrote them can review "+
			strings.Join(uncovered, ", ")+": they merge unreviewed")
		fix = append(fix, "Install one of "+strings.Join(missing, ", ")+
			" (a task is reviewed by a provider that did not write it), or set verify.review: false to say the work goes unreviewed.")
	}
	if len(detail) > 0 {
		if len(covered) > 0 {
			detail = append(detail, "the others have a reviewer: "+strings.Join(covered, ", "))
		}
		return Check{Name: name, Status: StatusWarn, Detail: strings.Join(detail, "; "), Remediation: strings.Join(fix, " ")}
	}
	if len(covered) == 0 {
		return Check{Name: name, Status: StatusSkip, Detail: "no task routes to a provider yet"}
	}
	return Check{Name: name, Status: StatusOK, Detail: "every task has an installed reviewer: " + strings.Join(covered, ", ") +
		" (whether it is logged in, within its budget and turned on shows when it is asked)"}
}

// reviewerNames is ci.ReviewBackends as a sentence names them.
func reviewerNames() string {
	names := make([]string, len(ci.ReviewBackends))
	for i, b := range ci.ReviewBackends {
		names[i] = string(b)
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " or " + names[last]
}

// reviewerFor is who verify asks to review writer's work: the configured
// reviewer unless it wrote the task or is not installed, else the first
// installed one that did not write it (internal/verify's Verifier.review).
func reviewerFor(configured, writer string, installed []string) string {
	if configured != "" && configured != writer && slices.Contains(installed, configured) {
		return configured
	}
	for _, b := range installed {
		if b != writer {
			return b
		}
	}
	return ""
}

// reviewerOCR is verify.reviewer's value for Open Code Review.
const reviewerOCR = "ocr"

// OCRReviews reports whether verify is set to have Open Code Review review.
func OCRReviews(cfg config.Config) bool {
	return cfg.Verify.Enabled && cfg.Verify.Review && cfg.Verify.Reviewer == reviewerOCR
}

// OCRApproved reports whether this person approved Open Code Review for the
// project at root, with the provider and model of cfg. warn, nil for none,
// gets why an approval could not be read.
func OCRApproved(ctx context.Context, root string, cfg config.Config, warn func(string)) bool {
	path, err := approvals.Path()
	if err != nil {
		if warn != nil {
			warn(err.Error())
		}
		return false
	}
	return approvals.NewReader(path, root, warn).OCR(ctx, cfg.Verify.OCRProvider, cfg.Verify.ReviewModel)
}

// OCRUsable reports whether the `ocr` on this machine is one verify runs.
func OCRUsable(c ocrtool.OCRCheck) bool {
	return c.Installed && c.Other == "" && !c.TooOld && c.Problem == ""
}

// CheckRunReviewer is CheckReviewer for the project at root, and for Open
// Code Review says where the code goes and what this machine still lacks
// (F30). It sends nothing and pays for nothing.
func CheckRunReviewer(ctx context.Context, root string, cfg config.Config, writers []string, onPath func(string) bool) Check {
	if !OCRReviews(cfg) {
		return CheckReviewer(cfg, writers, onPath)
	}
	var detail, fix []string
	ready := true
	lacks := func(what, how string) {
		ready = false
		detail = append(detail, what)
		if how != "" {
			fix = append(fix, how)
		}
	}

	provider, model := cfg.Verify.OCRProvider, cfg.Verify.ReviewModel
	valid := approvals.ValidOCR(provider, model)
	// What did not answer before ctx ended is not said to be missing: who set
	// a deadline asks only for what is known.
	switch {
	case ctx.Err() != nil:
	case valid != nil:
		lacks(approvals.Printable(valid.Error()), "Fix it in .orchestrator/config.yaml.")
	default:
		unread := ""
		switch approved := OCRApproved(ctx, root, cfg, func(msg string) { unread = msg }); {
		case approved:
			detail = append(detail, approvals.OCRSentence(provider, model))
		case ctx.Err() != nil: // cut off: nothing is known of it
		case unread != "":
			lacks("could not tell whether Open Code Review is approved for this project: "+unread, "")
		default:
			lacks("Open Code Review is not approved for this project on this machine, so it is sent nothing",
				"Run `orch approve ocr`.")
		}
	}

	environ := router.EnvFrom(ctx)
	if environ == nil {
		environ = os.Environ()
	}
	check := ocrtool.CheckOCR(ctx, environ)
	switch {
	case !check.Installed:
		lacks("ocr is not installed", "Install it: brew install open-code-review.")
	case check.Other != "":
		lacks("the ocr on the PATH is another program ("+approvals.Printable(check.Other)+")",
			"Install Open Code Review ahead of it: brew install open-code-review.")
	case check.TooOld:
		lacks("ocr "+check.Version+" is too old ("+ocrtool.MinOCRVersion+" or newer)",
			"Update it: brew upgrade open-code-review.")
	case check.Problem != "" && ctx.Err() != nil: // it did not answer
	case check.Problem != "":
		lacks("ocr could not be checked: "+approvals.Printable(check.Problem), "")
	case valid == nil:
		const setKey = `Set one: OCR_HOME="$HOME/.orch/ocr" ocr config provider`
		switch exit, err := probeOCRKey(ctx, provider, model); {
		case err == nil && exit == 0:
			detail = append(detail, "a key is set (whether it works is not checked)")
		case err == nil && exit == 1:
			lacks("no key is set", setKey)
		case ctx.Err() != nil: // it did not answer
		default:
			lacks("could not tell whether a key is set", "")
		}
	}

	if ready {
		return Check{Name: "verify.reviewer", Status: StatusOK, Detail: strings.Join(detail, "; ")}
	}
	// What OCR does not review goes to another provider, when there is one.
	others := cfg
	others.Verify.Reviewer = ""
	if c := CheckReviewer(others, writers, onPath); c.Status == StatusWarn {
		detail, fix = append(detail, c.Detail), append(fix, c.Remediation)
	}
	return Check{Name: "verify.reviewer", Status: StatusWarn,
		Detail: strings.Join(detail, "; "), Remediation: strings.Join(fix, " ")}
}

const ocrProbeTimeout = 30 * time.Second

// probeOCRKey asks `ocr` to review nothing, HEAD against HEAD, with orch's
// OCR settings: it exits 0 when a key is configured and 1 when not, and sends
// nothing. It runs in an empty repository of its own, so that no file of the
// project is read and its session is told from any other, and removed.
func probeOCRKey(ctx context.Context, provider, model string) (int, error) {
	home, err := ocrtool.Home()
	if err != nil {
		return 0, err
	}
	// Without the folder there is no setting, and so no key; doctor makes none.
	if _, err := os.Stat(home); errors.Is(err, os.ErrNotExist) {
		return 1, nil
	}
	bin, err := router.LookPath(ctx, "ocr")
	if err != nil {
		return 0, err
	}
	tmp, err := os.MkdirTemp("", "orch-doctor-ocr-*")
	if err != nil {
		return 0, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	repo := filepath.Join(tmp, "probe")
	if err := os.Mkdir(repo, 0o700); err != nil {
		return 0, err
	}
	// The variables a run of verify gives ocr (internal/verify's ocrEnv).
	env := []string{"OCR_HOME=" + home, "OCR_NO_UPDATE=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}
	for _, k := range []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "OPENROUTER_API_KEY",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR"} {
		if v, ok := lookupEnv(ctx, k); ok {
			env = append(env, k+"="+v)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, ocrProbeTimeout)
	defer cancel()
	run := func(name string, args ...string) error {
		if found, err := router.LookPath(ctx, name); err == nil {
			name = found
		}
		cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- git, or the ocr on the person's PATH; provider and model passed ValidOCR
		cmd.Dir, cmd.Env = repo, env
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		cmd.WaitDelay = time.Second
		return cmd.Run()
	}
	if err := run("git", "init", "-q"); err != nil {
		return 0, fmt.Errorf("git init: %w", err)
	}
	if err := run("git", "-c", "user.name=orch", "-c", "user.email=orch@localhost",
		"commit", "-q", "--allow-empty", "-m", "probe"); err != nil {
		return 0, fmt.Errorf("git commit: %w", err)
	}
	// The session folder is named after the repository's path.
	defer func() {
		sessions := filepath.Join(home, "sessions")
		entries, _ := os.ReadDir(sessions)
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), filepath.Base(tmp)+"-probe") {
				_ = os.RemoveAll(filepath.Join(sessions, e.Name()))
			}
		}
	}()
	err = run(bin, "review", "--from", "HEAD", "--to", "HEAD", "--format", "json", "--audience", "agent",
		"--provider", provider, "--model", model)
	var exit *exec.ExitError
	if errors.As(err, &exit) && ctx.Err() == nil {
		return exit.ExitCode(), nil
	}
	return 0, err
}

// lookupEnv is os.LookupEnv in ctx's environment (router.WithEnv).
func lookupEnv(ctx context.Context, name string) (string, bool) {
	env := router.EnvFrom(ctx)
	if env == nil {
		return os.LookupEnv(name)
	}
	value, found := "", false
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			value, found = v, true
		}
	}
	return value, found
}
