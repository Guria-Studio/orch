package vcs

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// gitlabPipelineStatusMap ports _CI_STATE_MAP from orchestrator/vcs/gitlab.py,
// with one intentional divergence: "canceled" maps to CIPending, not
// CIFailure (#252) — see the matching comment on githubConclusionMap.
var gitlabPipelineStatusMap = map[string]CIState{
	"success":              CISuccess,
	"failed":               CIFailure,
	"canceled":             CIPending,
	"skipped":              CISuccess,
	"running":              CIPending,
	"pending":              CIPending,
	"created":              CIPending,
	"waiting_for_resource": CIPending,
	"preparing":            CIPending,
	"scheduled":            CIPending,
	"manual":               CIPending,
}

// GitLabProvider drives MR creation, CI polling, and merges through the
// `glab` CLI. Ports GitLabProvider (orchestrator/vcs/gitlab.py).
type GitLabProvider struct {
	host string
}

// NewGitLabProvider builds a GitLabProvider talking to host (e.g.
// "gitlab.com" or a self-hosted instance).
func NewGitLabProvider(host string) *GitLabProvider {
	return &GitLabProvider{host: host}
}

func (p *GitLabProvider) env() []string {
	return []string{"GITLAB_HOST=" + p.host}
}

func (p *GitLabProvider) CreatePR(head, base, title, body string) (string, error) {
	if err := checkBinary("glab"); err != nil {
		return "", err
	}
	out, err := run("glab", p.env(),
		"mr", "create",
		"--title", title,
		"--description", body,
		"--source-branch", head,
		"--target-branch", base,
		"--yes",
	)
	if err != nil {
		if authErr := checkAuth("glab", p.env()); authErr != nil {
			return "", authErr
		}
		// As on GitHub (#532): only "no commits" means no changes; any other
		// refusal is an error, not an agent that did nothing.
		if noCommits(err) {
			return "", nil
		}
		return "", err
	}
	url := lastNonEmptyLine(out)
	if url == "" {
		return "", nil
	}
	return url, nil
}

type gitlabMRView struct {
	HasConflicts bool `json:"has_conflicts"`
	HeadPipeline struct {
		ID     json.Number `json:"id"`
		Status string      `json:"status"`
	} `json:"head_pipeline"`
}

func (p *GitLabProvider) CIStatus(prURL string) (CIState, error) {
	if err := checkBinary("glab"); err != nil {
		return "", err
	}
	iid := iidFromURL(prURL)
	if iid == "" {
		return CIPending, nil
	}

	out, err := run("glab", p.env(), "mr", "view", iid, "--output", "json")
	if err != nil {
		return CIPending, nil
	}

	var view gitlabMRView
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		return CIPending, nil
	}
	if view.HeadPipeline.Status == "" {
		// No pipeline at all: see CINone and CIConflict.
		if view.HasConflicts {
			return CIConflict, nil
		}
		return CINone, nil
	}
	if mapped, ok := gitlabPipelineStatusMap[view.HeadPipeline.Status]; ok {
		return mapped, nil
	}
	return CIPending, nil
}

// PRState is not implemented for GitLab: `glab mr view --output json` does
// carry the MR's `state`, but this package has no real glab capture to pin its
// spelling to (testdata/fakebin/glab is hand-written), and a guessed parser
// that misreads "merged" would finish tasks nobody accepted. The poller treats
// ErrPRStateUnsupported as "unknown" and keeps polling CI as before.
func (p *GitLabProvider) PRState(string) (PRState, error) {
	return "", ErrPRStateUnsupported
}

// PRHead reads the MR's state and head commit (`sha`). Only "merged" and
// "closed" settle it: any other spelling is taken for open, so a task is
// never finished on a guess.
func (p *GitLabProvider) PRHead(prURL string) (PRHead, error) {
	if err := checkBinary("glab"); err != nil {
		return PRHead{}, err
	}
	iid := iidFromURL(prURL)
	if iid == "" {
		return PRHead{}, fmt.Errorf("%q is not a merge request URL", prURL)
	}
	out, err := run("glab", p.env(), "mr", "view", iid, "--output", "json")
	if err != nil {
		return PRHead{}, fmt.Errorf("glab mr view %s: %w", iid, err)
	}
	var view struct {
		State string `json:"state"`
		SHA   string `json:"sha"`
	}
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		return PRHead{}, fmt.Errorf("parsing glab mr view output for %s: %w", prURL, err)
	}
	head := PRHead{State: PROpen, SHA: view.SHA}
	switch view.State {
	case "merged":
		head.State = PRMerged
	case "closed":
		head.State = PRClosed
	}
	return head, nil
}

type gitlabJob struct {
	ID     json.Number `json:"id"`
	Status string      `json:"status"`
}

func (p *GitLabProvider) CILogs(prURL string) (string, error) {
	if err := checkBinary("glab"); err != nil {
		return "", err
	}
	iid := iidFromURL(prURL)
	if iid == "" {
		return "", nil
	}

	viewOut, err := run("glab", p.env(), "mr", "view", iid, "--output", "json")
	if err != nil {
		return "", nil
	}
	var view gitlabMRView
	if err := json.Unmarshal([]byte(viewOut), &view); err != nil {
		return "", nil
	}
	pipelineID := view.HeadPipeline.ID.String()
	if pipelineID == "" {
		return "", nil
	}

	jobsOut, err := run("glab", p.env(), "pipeline", "jobs", pipelineID, "--output", "json")
	if err != nil {
		return "", nil
	}
	var jobs []gitlabJob
	if err := json.Unmarshal([]byte(jobsOut), &jobs); err != nil {
		return "", nil
	}

	var failedIDs []string
	for _, j := range jobs {
		if j.Status == "failed" {
			failedIDs = append(failedIDs, j.ID.String())
		}
	}
	if len(failedIDs) > 3 {
		failedIDs = failedIDs[:3]
	}

	var logs []string
	for _, jobID := range failedIDs {
		traceOut, err := run("glab", p.env(), "pipeline", "trace", jobID)
		if err == nil {
			logs = append(logs, traceOut)
		}
	}
	combined := strings.Join(logs, "\n---\n")
	return truncate(combined, maxLogChars), nil
}

func (p *GitLabProvider) MergePR(prURL string, squash, auto bool) error {
	return p.merge(prURL, squash, auto)
}

// MergeHead is HeadMerger's.
func (p *GitLabProvider) MergeHead(prURL, sha string) error {
	if sha == "" {
		return errNoHead
	}
	return p.merge(prURL, true, false, "--sha", sha)
}

func (p *GitLabProvider) merge(prURL string, squash, auto bool, more ...string) error {
	if err := checkBinary("glab"); err != nil {
		return err
	}
	iid := iidFromURL(prURL)
	if iid == "" {
		return ErrMergeFailed
	}

	args := []string{"mr", "merge", iid, "--yes"}
	if squash {
		args = append(args, "--squash")
	}
	if auto {
		args = append(args, "--when-pipeline-succeeds")
	}
	args = append(args, more...)
	if _, err := run("glab", p.env(), args...); err != nil {
		if authErr := checkAuth("glab", p.env()); authErr != nil {
			return authErr
		}
		// glab's stderr is kept so the caller can say why (#347). GitLab
		// has no equivalent of mergeStateStatus read here, so every failure
		// is worth another try; the caller bounds how many.
		return &MergeError{Detail: mergeDetail(err), Retryable: true}
	}
	return nil
}

// iidFromURL extracts the numeric MR IID from ".../merge_requests/<iid>".
// Ports GitLabProvider._iid_from_url.
func iidFromURL(url string) string {
	parts := strings.Split(strings.TrimRight(url, "/"), "/")
	for i, part := range parts {
		if part == "merge_requests" && i+1 < len(parts) {
			candidate := parts[i+1]
			if _, err := strconv.Atoi(candidate); err == nil {
				return candidate
			}
			return ""
		}
	}
	return ""
}
