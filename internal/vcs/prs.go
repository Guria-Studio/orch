package vcs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// MaxOpenPRs caps one listing of open pull requests (docs/arch/005, C2).
const MaxOpenPRs = 100

// prListTimeout bounds one forge listing.
const prListTimeout = 20 * time.Second

// OpenPR is one open pull request or merge request.
type OpenPR struct {
	Number int
	URL    string
	Title  string
	Branch string
}

// PRList is the open pull requests of one repository.
type PRList struct {
	PRs       []OpenPR
	Truncated bool // MaxOpenPRs reached
}

// ListOpenPRs lists the open pull requests of the repository in dir with the
// CLI cfg names, in one `gh pr list` / `glab mr list` run. env, when non-nil,
// is the whole process environment of the run and the PATH the binary is
// looked up on (a daemon passes its login environment); nil inherits this
// process's. It returns a *CLIError for a missing binary or failed auth;
// other errors carry the CLI's last stderr line. Fork rows are dropped.
func ListOpenPRs(ctx context.Context, dir string, cfg Config, env []string) (PRList, error) {
	binary, args := "gh", []string{"pr", "list", "--state", "open",
		"--json", "number,url,title,headRefName,isCrossRepository",
		"--limit", fmt.Sprint(MaxOpenPRs)}
	parse := parseGHPRList
	if cfg.Provider == "gitlab" {
		host := cfg.Host
		if host == "" {
			host = "gitlab.com"
		}
		binary, args = "glab", []string{"mr", "list", "--output", "json",
			"--per-page", fmt.Sprint(MaxOpenPRs)}
		parse = parseGLabMRList
		env = append(baseEnv(env), "GITLAB_HOST="+host)
	}

	path, err := lookPathIn(binary, env)
	if err != nil {
		return PRList{}, &CLIError{Binary: binary, Reason: "not found in PATH", Err: err}
	}
	ctx, cancel := context.WithTimeout(ctx, prListTimeout)
	defer cancel()

	out, stderr, err := runPRCLI(ctx, dir, path, env, args...)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return PRList{}, cerr
		}
		line := truncate(lastNonEmptyLine(stderr), 200)
		if line == "" {
			line = err.Error()
		}
		if _, _, aerr := runPRCLI(ctx, dir, path, env, "auth", "status"); aerr != nil {
			if cerr := ctx.Err(); cerr != nil {
				return PRList{}, cerr
			}
			return PRList{}, &CLIError{Binary: binary, Reason: "not authenticated", Err: errors.New(line)}
		}
		return PRList{}, fmt.Errorf("vcs: %s %s %s: %s", binary, args[0], args[1], line)
	}
	return parse([]byte(out), MaxOpenPRs)
}

// baseEnv is env, or this process's environment when env is nil, as a copy
// that append can extend.
func baseEnv(env []string) []string {
	if env == nil {
		return os.Environ()
	}
	return append([]string(nil), env...)
}

// lookPathIn finds binary on the PATH of env (this process's when env is
// nil), which exec.LookPath cannot: it reads only the process's own.
func lookPathIn(binary string, env []string) (string, error) {
	if env == nil {
		return exec.LookPath(binary)
	}
	pathVal := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			pathVal = v // the last one wins, as in a process environment
		}
	}
	for _, d := range filepath.SplitList(pathVal) {
		if d == "" {
			d = "."
		}
		p := filepath.Join(d, binary)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", &exec.Error{Name: binary, Err: exec.ErrNotFound}
}

// runPRCLI runs path in dir under ctx, in its own process group, with env as
// the environment when non-nil. It returns stdout and stderr; err is non-nil
// for a failed start or a non-zero exit.
func runPRCLI(ctx context.Context, dir, path string, env []string, args ...string) (string, string, error) {
	// #nosec G204 -- path is a gh/glab binary this package resolved itself;
	// args are fixed subcommands.
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second // a grandchild holding the pipes must not outlive the cancel
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

type ghPRRow struct {
	Number            int    `json:"number"`
	URL               string `json:"url"`
	Title             string `json:"title"`
	HeadRefName       string `json:"headRefName"`
	IsCrossRepository bool   `json:"isCrossRepository"`
}

// parseGHPRList decodes `gh pr list --json number,url,title,headRefName,
// isCrossRepository`. Truncated is set when the CLI returned limit rows,
// counted before the cross-repository (fork) rows are dropped.
func parseGHPRList(data []byte, limit int) (PRList, error) {
	var rows []ghPRRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return PRList{}, fmt.Errorf("vcs: parse gh pr list: %w", err)
	}
	list := PRList{Truncated: len(rows) >= limit}
	for _, r := range rows {
		if r.IsCrossRepository {
			continue
		}
		list.PRs = append(list.PRs, OpenPR{Number: r.Number, URL: r.URL, Title: r.Title, Branch: r.HeadRefName})
	}
	return list, nil
}

type glabMRRow struct {
	IID             int    `json:"iid"`
	WebURL          string `json:"web_url"`
	Title           string `json:"title"`
	SourceBranch    string `json:"source_branch"`
	SourceProjectID int64  `json:"source_project_id"`
	TargetProjectID int64  `json:"target_project_id"`
}

// parseGLabMRList decodes `glab mr list --output json`, with the same limit
// and fork rules as parseGHPRList: a row whose source project is not its
// target project is a fork's.
func parseGLabMRList(data []byte, limit int) (PRList, error) {
	var rows []glabMRRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return PRList{}, fmt.Errorf("vcs: parse glab mr list: %w", err)
	}
	list := PRList{Truncated: len(rows) >= limit}
	for _, r := range rows {
		if r.SourceProjectID != r.TargetProjectID {
			continue
		}
		list.PRs = append(list.PRs, OpenPR{Number: r.IID, URL: r.WebURL, Title: r.Title, Branch: r.SourceBranch})
	}
	return list, nil
}
