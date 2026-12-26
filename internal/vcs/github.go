package vcs

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// githubConclusionMap ports _CI_STATE_MAP from orchestrator/vcs/github.py,
// with one intentional divergence: "cancelled" and "stale" map to CIPending,
// not CIFailure (#252). Cancelling a slow check to re-run it, or a check
// superseded by `concurrency: cancel-in-progress`, is not a code failure —
// mapping it to CIFailure made the poller re-dispatch the agent (spending a
// CI retry) while the real re-run was still on its way.
//
// "skipped" mapping to success (not to a distinct skipped state) is the
// actual Python behavior, not an oversight worth "fixing" here — see the
// go-migration-notes.md entry on this package for the discrepancy between
// that and the coordination brief's mention of a distinct skipped state.
var githubConclusionMap = map[string]CIState{
	"success":         CISuccess,
	"completed":       CISuccess,
	"failure":         CIFailure,
	"timed_out":       CIFailure,
	"action_required": CIFailure,
	"cancelled":       CIPending,
	"neutral":         CISuccess,
	"skipped":         CISuccess,
	"stale":           CIPending,
}

var githubInProgressStates = map[string]bool{
	"in_progress": true, "queued": true, "waiting": true, "requested": true, "pending": true,
	// gh reports a check that has not started as EXPECTED, which Python's
	// list does not name. Grouped with the rest of "not finished yet"
	// rather than falling through to the conclusion map, where an unknown
	// key already means pending — same answer, said on purpose.
	"expected": true,
}

// normalizeCheckState lowercases gh's UPPERCASE `state` so the two maps
// above — which are Python's vocabulary, lowercase, and are GitHub's own —
// can be looked up with it.
//
// The maps are not rewritten in uppercase because they are the ported
// tables: `_CI_STATE_MAP` in orchestrator/vcs/github.py is the reference,
// and a reader comparing the two files should see the same keys.
func normalizeCheckState(state string) string {
	return strings.ToLower(strings.TrimSpace(state))
}

// GitHubProvider drives PR creation, CI polling, and merges through the
// `gh` CLI. Ports GitHubProvider (orchestrator/vcs/github.py).
type GitHubProvider struct{}

// NewGitHubProvider builds a GitHubProvider. gh reads its own
// authentication from its config directory; no host/token is threaded
// through here, matching Python (GitHubProvider takes no constructor args).
func NewGitHubProvider() *GitHubProvider { return &GitHubProvider{} }

func (p *GitHubProvider) CreatePR(head, base, title, body string) (string, error) {
	if err := checkBinary("gh"); err != nil {
		return "", err
	}
	out, err := run("gh", nil, "pr", "create", "--title", title, "--body", body, "--head", head, "--base", base)
	if err != nil {
		if authErr := checkAuth("gh", nil); authErr != nil {
			return "", authErr
		}
		// gh refuses a branch that already has an open PR. A retry pushes to
		// the branch its first attempt opened one from, so that PR — now
		// carrying the retry's commit — is the one to watch (#386).
		if url := p.openPRFor(head); url != "" {
			return url, nil
		}
		// A branch with no commits over its base is "no changes": empty, as
		// before. Anything else — a network error, a rate limit — is the
		// error it is, not an agent that did nothing (#532).
		if noCommits(err) {
			return "", nil
		}
		return "", err
	}
	url := strings.TrimSpace(out)
	if url == "" {
		return "", nil
	}
	return url, nil
}

// openPRFor is the URL of head's open pull request, or "" when it has none
// or gh cannot say.
func (p *GitHubProvider) openPRFor(head string) string {
	out, err := run("gh", nil, "pr", "list", "--head", head, "--state", "open", "--json", "url", "--limit", "1")
	if err != nil {
		return ""
	}
	var prs []struct {
		URL string `json:"url"`
	}
	if json.Unmarshal([]byte(out), &prs) != nil || len(prs) == 0 {
		return ""
	}
	return prs[0].URL
}

// githubChecksRow is one entry of `gh pr checks --json name,state,bucket`.
//
// There is NO `conclusion` field, and asking for one is a usage error that
// makes gh exit non-zero — which is how this went unnoticed: both binaries
// asked for `state,conclusion`, gh refused the whole command, and the
// refusal was swallowed into "pending". See CIStatus.
//
// `state` is UPPERCASE (`SUCCESS`, `NEUTRAL`, `IN_PROGRESS`) — it carries the
// check's conclusion once it has one and its status before that, which is why
// one field answers both questions the maps below ask. `bucket` is gh's own
// lowercase normalisation (`pass`, `fail`, `pending`, `skipping`, `cancel`);
// captured but not mapped on, because the vocabulary this package ports is
// GitHub's own and `bucket` is gh's editorial summary of it.
//
// Captured from gh 2.100.0 — testdata/gh/2.100.0/.
type githubChecksRow struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Bucket string `json:"bucket"`
	Link   string `json:"link"`
}

func (p *GitHubProvider) CIStatus(prURL string) (CIState, error) {
	if err := checkBinary("gh"); err != nil {
		return "", err
	}
	// `state` only. `conclusion` is not a field gh offers, and asking for it
	// fails the whole command — see githubChecksRow.
	out, err := run("gh", nil, "pr", "checks", prURL, "--json", "name,state,bucket,link")
	var re *runError
	if errors.As(err, &re) && strings.Contains(re.stderr, "no checks reported") {
		// gh's own spelling of an empty list: exit 1 and this on stderr.
		return p.noChecks(prURL)
	}
	if err != nil {
		// Reported, not swallowed. Python returns "pending" here and so did
		// this, which is exactly what hid a command that could never succeed:
		// a run whose CI never resolves looks the same as one still waiting.
		// The poller logs this and carries on to the next task (cipoll.go),
		// so surfacing it costs nothing and buys the operator the one line
		// that says why nothing is finishing.
		return CIPending, fmt.Errorf("gh pr checks %s: %w", prURL, err)
	}

	var checks []githubChecksRow
	if err := json.Unmarshal([]byte(out), &checks); err != nil {
		return CIPending, fmt.Errorf("parsing gh pr checks output for %s: %w", prURL, err)
	}
	if len(checks) == 0 {
		return p.noChecks(prURL)
	}

	for _, c := range checks {
		if githubInProgressStates[normalizeCheckState(c.State)] {
			return CIPending, nil
		}
	}

	sawFailure := false
	allSuccess := true
	var failed []githubChecksRow
	for _, c := range checks {
		mapped, ok := githubConclusionMap[normalizeCheckState(c.State)]
		if !ok {
			mapped = CIPending
		}
		if mapped == CIFailure {
			sawFailure = true
			failed = append(failed, c)
		}
		if mapped != CISuccess {
			allSuccess = false
		}
	}
	if sawFailure {
		for _, c := range failed {
			if !p.jobNeverStarted(c.Link) {
				return CIFailure, nil
			}
		}
		return CINotStarted, nil
	}
	if allSuccess {
		return CISuccess, nil
	}
	return CIPending, nil
}

// reActionsJob is an Actions job's check link:
// https://<host>/<owner>/<repo>/actions/runs/<run>/job/<job>.
var reActionsJob = regexp.MustCompile(`^https://([^/]+)/([^/]+)/([^/]+)/actions/runs/\d+/job/(\d+)$`)

// jobNeverStarted reports whether link is an Actions job that got no runner
// and ran no step — what GitHub does with a job it refuses to start (#501).
// Anything it cannot tell, including a check that is not an Actions job
// (those have no steps either), is false: the failure stays a failure.
func (p *GitHubProvider) jobNeverStarted(link string) bool {
	m := reActionsJob.FindStringSubmatch(link)
	if m == nil {
		return false
	}
	out, err := run("gh", nil, "api", "--hostname", m[1], "repos/"+m[2]+"/"+m[3]+"/actions/jobs/"+m[4])
	if err != nil {
		return false
	}
	var job struct {
		RunnerID int64             `json:"runner_id"`
		Steps    []json.RawMessage `json:"steps"`
	}
	if json.Unmarshal([]byte(out), &job) != nil {
		return false
	}
	return job.RunnerID == 0 && len(job.Steps) == 0
}

// noChecks tells a PR that has no checks because it conflicts with its base
// from one that simply has none. An unreadable answer is pending with the
// error, never none: none can end in the task being finished.
func (p *GitHubProvider) noChecks(prURL string) (CIState, error) {
	out, err := run("gh", nil, "pr", "view", prURL, "--json", "mergeable")
	if err != nil {
		return CIPending, fmt.Errorf("gh pr view %s --json mergeable: %w", prURL, err)
	}
	var view struct {
		Mergeable string `json:"mergeable"`
	}
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		return CIPending, fmt.Errorf("parsing gh pr view output for %s: %w", prURL, err)
	}
	if view.Mergeable == "CONFLICTING" {
		return CIConflict, nil
	}
	return CINone, nil
}

// githubPRStates maps `gh pr view --json state`'s UPPERCASE values. Captured
// from gh 2.100.0 — testdata/gh/2.100.0/pr-view-state-*.json.
var githubPRStates = map[string]PRState{
	"OPEN":   PROpen,
	"MERGED": PRMerged,
	"CLOSED": PRClosed,
}

func (p *GitHubProvider) PRState(prURL string) (PRState, error) {
	if err := checkBinary("gh"); err != nil {
		return "", err
	}
	out, err := run("gh", nil, "pr", "view", prURL, "--json", "state")
	if err != nil {
		return "", fmt.Errorf("gh pr view %s --json state: %w", prURL, err)
	}
	var view struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		return "", fmt.Errorf("parsing gh pr view output for %s: %w", prURL, err)
	}
	st, ok := githubPRStates[view.State]
	if !ok {
		return "", fmt.Errorf("gh pr view %s: unrecognized state %q", prURL, view.State)
	}
	return st, nil
}

// NoCILogNote is what the agent's CI feedback says when a failing check left
// no log to show: a job cancelled, timed out or never started prints
// nothing to `gh run view --log-failed` (#598).
const NoCILogNote = "No failure log could be captured (possible infra, cancelled or timed-out failure). " +
	"Check the run or PR URL above; if the failure is unrelated to your change, say so in your status note."

// githubPRView is the part of `gh pr view --json statusCheckRollup,headRefOid`
// CILogs reads. The rollup mixes Actions check runs (name, conclusion,
// detailsUrl) with commit statuses (context, state, targetUrl), and gh
// prints both verdicts in UPPERCASE (testdata/gh/2.101.0/pr-view-rollup-failure.json).
type githubPRView struct {
	HeadRefOid        string `json:"headRefOid"`
	StatusCheckRollup []struct {
		Name       string `json:"name"`
		Context    string `json:"context"`
		Conclusion string `json:"conclusion"`
		State      string `json:"state"`
		DetailsURL string `json:"detailsUrl"`
		TargetURL  string `json:"targetUrl"`
	} `json:"statusCheckRollup"`
}

// githubFailedCheck is one red entry of the rollup, as the agent is told it.
type githubFailedCheck struct{ name, verdict, url string }

// maxLoggedRuns bounds the `gh run view --log-failed` calls per CI failure,
// as GitLab's CILogs bounds its job traces.
const maxLoggedRuns = 3

var reTrailingDigits = regexp.MustCompile(`(\d+)$`)

// CILogs tells the agent what failed: the commit, each failing check with its
// verdict and URL, then the failed jobs' logs. A failure with no log to show
// (cancelled, timed out, an infra fault, gh refusing) still names the checks
// and says no log was captured, never an empty answer for a red PR (#598).
// It returns "" only when nothing in the rollup failed or gh could not be read.
func (p *GitHubProvider) CILogs(prURL string) (string, error) {
	if err := checkBinary("gh"); err != nil {
		return "", err
	}
	viewOut, err := run("gh", nil, "pr", "view", prURL, "--json", "statusCheckRollup,headRefOid")
	if err != nil {
		return "", nil
	}

	var view githubPRView
	if err := json.Unmarshal([]byte(viewOut), &view); err != nil {
		return "", nil
	}

	var failed []githubFailedCheck
	for _, c := range view.StatusCheckRollup {
		verdict := normalizeCheckState(c.Conclusion)
		if verdict == "" {
			verdict = normalizeCheckState(c.State)
		}
		if githubConclusionMap[verdict] != CIFailure && verdict != "error" {
			continue
		}
		name, url := c.Name, c.DetailsURL
		if name == "" {
			name = c.Context
		}
		if url == "" {
			url = c.TargetURL
		}
		failed = append(failed, githubFailedCheck{name: name, verdict: verdict, url: url})
	}
	if len(failed) == 0 {
		return "", nil
	}

	var b strings.Builder
	if view.HeadRefOid != "" {
		b.WriteString("Commit: " + view.HeadRefOid + "\n")
	}
	b.WriteString("Failing checks:\n")
	for _, c := range failed {
		fmt.Fprintf(&b, "- %s: %s %s\n", c.name, c.verdict, c.url)
	}

	var logs []string
	seen := map[string]bool{}
	for _, c := range failed {
		runID := runIDFromURL(c.url)
		if runID == "" || seen[runID] || len(seen) == maxLoggedRuns {
			continue
		}
		seen[runID] = true
		out, err := run("gh", nil, "run", "view", runID, "--log-failed")
		if err == nil && strings.TrimSpace(out) != "" {
			logs = append(logs, out)
		}
	}
	if len(logs) == 0 {
		b.WriteString("\n" + NoCILogNote + "\n")
		return truncate(b.String(), maxLogChars), nil
	}
	// A failed job's log opens with runner setup and ends with the error,
	// so a long one keeps its end.
	b.WriteString("\n")
	log := strings.Join(logs, "\n---\n")
	if room := maxLogChars - b.Len(); len(log) > room {
		const cut = "…\n"
		log = cut + log[len(log)-max(room-len(cut), 0):]
	}
	b.WriteString(log)
	return truncate(b.String(), maxLogChars), nil
}

// runIDFromURL extracts the Actions run ID from a check's URL
// (".../actions/runs/<id>" or ".../actions/runs/<id>/job/<job-id>"). The
// Python port took the rightmost number, which on gh's real URLs is the job
// ID: `gh run view <job id>` then failed and the agent got no log (#598).
// A URL that is not an Actions run (a commit check run's ".../runs/<id>", an
// external status) has no run to read and yields "".
func runIDFromURL(url string) string {
	parts := strings.Split(strings.TrimRight(url, "/"), "/")
	for i := 1; i+1 < len(parts); i++ {
		if parts[i-1] == "actions" && parts[i] == "runs" && isAllDigits(parts[i+1]) {
			return parts[i+1]
		}
	}
	return ""
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	_, err := strconv.Atoi(s)
	return err == nil
}

// PRHead reads the PR's state and head commit as GitHub has them now.
func (p *GitHubProvider) PRHead(prURL string) (PRHead, error) {
	if err := checkBinary("gh"); err != nil {
		return PRHead{}, err
	}
	out, err := run("gh", nil, "pr", "view", prURL, "--json", "state,headRefOid")
	if err != nil {
		return PRHead{}, fmt.Errorf("gh pr view %s: %w", prURL, err)
	}
	var view struct {
		State      string `json:"state"`
		HeadRefOid string `json:"headRefOid"`
	}
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		return PRHead{}, fmt.Errorf("parsing gh pr view output for %s: %w", prURL, err)
	}
	st, ok := githubPRStates[view.State]
	if !ok {
		return PRHead{}, fmt.Errorf("gh pr view %s: unrecognized state %q", prURL, view.State)
	}
	return PRHead{State: st, SHA: view.HeadRefOid}, nil
}

// mergeQueueQuery asks whether a branch has GitHub's merge queue on.
const mergeQueueQuery = `query($owner:String!,$name:String!,$branch:String!){repository(owner:$owner,name:$name){mergeQueue(branch:$branch){id url}}}`

var reGitHubRepo = regexp.MustCompile(`^https://[^/]+/([^/]+)/([^/]+)/pull/\d+`)

// MergeQueueActive reports whether the base branch of prURL's repository has
// GitHub's merge queue on (#522): orch then leaves the order to GitHub and
// only runs its semantic checks. testdata/gh/2.101.0/graphql-merge-queue-*.json.
func (p *GitHubProvider) MergeQueueActive(prURL, baseBranch string) (bool, error) {
	if err := checkBinary("gh"); err != nil {
		return false, err
	}
	m := reGitHubRepo.FindStringSubmatch(prURL)
	if m == nil {
		return false, fmt.Errorf("merge queue: %q is not a GitHub pull request URL", prURL)
	}
	out, err := run("gh", nil, "api", "graphql", "-f", "query="+mergeQueueQuery,
		"-F", "owner="+m[1], "-F", "name="+m[2], "-F", "branch="+baseBranch)
	if err != nil {
		return false, fmt.Errorf("gh api graphql (merge queue of %s/%s %s): %w", m[1], m[2], baseBranch, err)
	}
	var resp struct {
		Data struct {
			Repository struct {
				MergeQueue *struct {
					ID string `json:"id"`
				} `json:"mergeQueue"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return false, fmt.Errorf("parsing the merge queue of %s/%s: %w", m[1], m[2], err)
	}
	return resp.Data.Repository.MergeQueue != nil, nil
}

func (p *GitHubProvider) MergePR(prURL string, squash, auto bool) error {
	return p.merge(prURL, squash, auto)
}

// MergeHead is HeadMerger's.
func (p *GitHubProvider) MergeHead(prURL, sha string) error {
	if sha == "" {
		return errNoHead
	}
	return p.merge(prURL, true, false, "--match-head-commit", sha)
}

func (p *GitHubProvider) merge(prURL string, squash, auto bool, more ...string) error {
	if err := checkBinary("gh"); err != nil {
		return err
	}
	args := []string{"pr", "merge", prURL}
	if squash {
		args = append(args, "--squash")
	}
	if auto {
		args = append(args, "--auto")
	}
	args = append(args, more...)
	_, err := run("gh", nil, args...)
	if err == nil {
		return nil
	}
	if authErr := checkAuth("gh", nil); authErr != nil {
		return authErr
	}
	return p.diagnoseMerge(prURL, mergeDetail(err))
}

// githubRetryableMergeStates are the mergeStateStatus values a failed merge
// can come back from without anyone touching the PR (#347):
//
//   - UNKNOWN: GitHub is still computing mergeability, which it does again
//     every time the base moves — right after a sibling PR merged.
//   - BLOCKED: a required check or review is not satisfied yet; a check that
//     is re-running is the transient case.
//   - CLEAN / HAS_HOOKS / UNSTABLE: mergeable now. The failure was the base
//     moving under the merge ("Base branch was modified"), or gh asked to
//     arm `--auto` on a repository without auto-merge while the PR was not
//     yet mergeable; asked again, gh merges a mergeable PR directly.
//
// Not here: DIRTY (conflicts) and DRAFT need a person; BEHIND is handled by
// updating the branch.
var githubRetryableMergeStates = map[string]bool{
	"UNKNOWN": true, "BLOCKED": true, "CLEAN": true, "HAS_HOOKS": true, "UNSTABLE": true,
}

// diagnoseMerge reads the PR after a failed `gh pr merge` and says what the
// failure was. A PR that turns out merged is success: a concurrent merge, or
// auto-merge firing between the two calls. A PR behind its base is brought
// up to date, which re-runs its CI.
func (p *GitHubProvider) diagnoseMerge(prURL, detail string) error {
	out, err := run("gh", nil, "pr", "view", prURL, "--json", "state,mergeStateStatus")
	if err != nil {
		// Could not tell: the merge failure itself is the answer, and it is
		// worth another try — a flaky API is the likeliest reason for both.
		return &MergeError{Detail: detail, Retryable: true}
	}
	var view struct {
		State            string `json:"state"`
		MergeStateStatus string `json:"mergeStateStatus"`
	}
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		return &MergeError{Detail: detail, Retryable: true}
	}
	if view.State == "MERGED" {
		return nil
	}
	ms := view.MergeStateStatus
	if view.State == "CLOSED" {
		return &MergeError{Detail: detail, MergeState: ms}
	}
	if ms == "BEHIND" {
		// The repository requires branches to be up to date before merging,
		// and the base moved. Merge the base in; CI runs on the new head.
		if _, upErr := run("gh", nil, "pr", "update-branch", prURL); upErr != nil {
			return &MergeError{
				Detail:     detail + "; gh pr update-branch: " + mergeDetail(upErr),
				MergeState: ms, Retryable: true,
			}
		}
		return &MergeError{Detail: detail, MergeState: ms, Retryable: true, BranchUpdated: true}
	}
	return &MergeError{Detail: detail, MergeState: ms, Retryable: githubRetryableMergeStates[ms]}
}
