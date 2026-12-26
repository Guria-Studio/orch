package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/findings"
)

// The agents' reports about orch, in the window (docs/DOGFOODING.md, #536).
//
// An agent's orch_report_finding queues a redacted report in its project's
// orch.db; `orch findings` and the dashboard's System › Findings page review
// it. The app reads that same queue through the projects' API it already
// serves — /p/<id>/api/findings of this Mac's portfolio, /r/<sid>/p/<id>/…
// of a server's through the bridge — on the watch tick (watch.go), and for a
// report it has not seen this session either asks the person (the "findings"
// event: the page's dialog shows the title and body exactly as they would be
// filed) or, with Prefs.FindingsAutoSend on, sends it itself. Sending and
// dismissing are the API's own POST …/findings/<n>/send|dismiss, the routes
// the Findings page posts: findings.Send through gh, as `orch findings send
// <n>`, and findings.Dismiss. A server's report is filed by the server's gh.
//
// A report asked about and left undecided is not asked about again this
// session (it stays queued; the next launch asks again). A report with a
// secret redacted from it is always asked about: what came close to a
// credential is for a person to read (#1007). An automatic send
// that fails stops the automatic sends until the person acts — turns the
// preference on again in Settings, or a Send of theirs goes through — so a
// missing or signed-out gh is not tried again on every tick.

// FindingNotice is one queued report, as the dialog shows it.
type FindingNotice struct {
	// Key names the report across this Mac and the servers.
	Key string `json:"key"`
	// ServerID and Server are the server the project is on (its id and
	// display name), both empty for this Mac.
	ServerID    string `json:"serverId,omitempty"`
	Server      string `json:"server,omitempty"`
	ProjectID   string `json:"projectId"`
	ProjectName string `json:"projectName"`
	// ID is the report's id in the project's queue (`orch findings send ID`).
	ID int64 `json:"id"`
	// Title and Body are the issue exactly as sending would file it.
	Title    string `json:"title"`
	Body     string `json:"body"`
	TaskID   string `json:"taskId,omitempty"`
	QueuedAt string `json:"queuedAt"`
	// Repo is where it would be filed.
	Repo string `json:"repo"`
	// Hold is that a secret was redacted from it, or would be by the rules of
	// this app when an older orch queued it: only a person sends it.
	Hold bool `json:"hold,omitempty"`
}

// FindingSent is a report the app sent by itself, and the issue it became.
type FindingSent struct {
	Finding FindingNotice `json:"finding"`
	URL     string        `json:"url"`
}

// FindingFailure is an automatic send that failed: Error is the English
// sentence, Code and Params what the page translates.
type FindingFailure struct {
	Finding FindingNotice     `json:"finding"`
	Error   string            `json:"error"`
	Code    string            `json:"code,omitempty"`
	Params  map[string]string `json:"params,omitempty"`
}

// FindingsEvent is the "findings" event of one tick: the reports to ask
// about, those sent by themselves, and the automatic send that failed (its
// report is in Ask too).
type FindingsEvent struct {
	Ask    []FindingNotice `json:"ask,omitempty"`
	Sent   []FindingSent   `json:"sent,omitempty"`
	Failed *FindingFailure `json:"failed,omitempty"`
}

func init() { application.RegisterEvent[FindingsEvent]("findings") }

// findingSource is one portfolio a tick read: this Mac's (serverID "") or a
// connected server's, and its rows of the folders this Mac added there.
type findingSource struct {
	serverID, server string
	rows             []portfolioRow
}

// Findings is bound: Send, Dismiss and SetAutoSend for the dialog and
// Settings; check is the watch tick's.
type Findings struct {
	projects *Projects    // the preference
	local    http.Handler // this Mac's portfolio
	bridge   http.Handler // the servers' at /r/<sid>/…; nil: none
	emit     func(name string, data any)

	mu sync.Mutex
	// seen are the reports announced this session (asked about, or sent by
	// themselves), by key.
	seen map[string]bool
	// paused is set by an automatic send that failed: reports are asked
	// about instead until the person acts.
	paused bool
}

func newFindings(p *Projects, local, bridge http.Handler) *Findings {
	return &Findings{projects: p, local: local, bridge: bridge, seen: map[string]bool{}}
}

func findingKey(serverID, projectID string, id int64) string {
	return serverID + "\x00" + projectID + "\x00" + strconv.FormatInt(id, 10)
}

// check reads every project's queue and announces the reports not seen yet
// this session: sent by themselves with the preference on (and not paused)
// unless Hold, else asked about.
func (f *Findings) check(sources []findingSource) {
	var fresh []FindingNotice
	for _, src := range sources {
		for _, r := range src.rows {
			for _, n := range f.queued(src, r) {
				f.mu.Lock()
				isNew := !f.seen[n.Key]
				f.seen[n.Key] = true
				f.mu.Unlock()
				if isNew {
					fresh = append(fresh, n)
				}
			}
		}
	}
	if len(fresh) == 0 {
		return
	}
	var ev FindingsEvent
	for _, n := range fresh {
		on := f.projects.Prefs().FindingsAutoSend
		f.mu.Lock()
		auto := on && !f.paused
		f.mu.Unlock()
		if !auto || n.Hold {
			ev.Ask = append(ev.Ask, n)
			continue
		}
		u, err := f.send(n.ServerID, n.ProjectID, n.ID)
		if err != nil {
			f.mu.Lock()
			f.paused = true
			f.mu.Unlock()
			code, params := codeOf(err)
			ev.Failed = &FindingFailure{Finding: n, Error: err.Error(), Code: code, Params: params}
			ev.Ask = append(ev.Ask, n)
			continue
		}
		ev.Sent = append(ev.Sent, FindingSent{Finding: n, URL: u})
	}
	if f.emit != nil {
		f.emit("findings", ev)
	}
}

// findingRow is the part of GET …/api/findings's row the app reads
// (internal/dashboard/findingsroutes.go).
type findingRow struct {
	ID       int64  `json:"id"`
	Status   string `json:"status"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	TaskID   string `json:"task_id"`
	QueuedAt string `json:"queued_at"`
}

// holdsSecret reports whether a secret was redacted from text, or would be by
// this app's rules: an older orch on a server shows and files a report with
// the ones it has.
func holdsSecret(text string) bool {
	return strings.Contains(findings.Redact(text, ""), findings.Redacted)
}

// queued is project r's reports waiting for the operator; none when its
// queue cannot be read (no projects yet, one being reopened, an offline
// server's kept answer).
func (f *Findings) queued(src findingSource, r portfolioRow) []FindingNotice {
	h, base := f.handler(src.serverID)
	if h == nil {
		return nil
	}
	rec := f.do(h, http.MethodGet, base+findingsPath(r.ID))
	if rec.Code != http.StatusOK || rec.Header().Get(offlineHeader) != "" {
		return nil
	}
	var body struct {
		Findings []findingRow `json:"findings"`
		Repo     string       `json:"repo"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		return nil
	}
	name := r.Name
	if name == "" {
		name = r.ID
	}
	var out []FindingNotice
	for _, q := range body.Findings {
		if q.Status != "queued" {
			continue
		}
		out = append(out, FindingNotice{Key: findingKey(src.serverID, r.ID, q.ID), ServerID: src.serverID, Server: src.server,
			ProjectID: r.ID, ProjectName: name, ID: q.ID, Title: q.Title, Body: q.Body, TaskID: q.TaskID,
			QueuedAt: q.QueuedAt, Repo: body.Repo, Hold: holdsSecret(q.Title) || holdsSecret(q.Body)})
	}
	return out
}

// Send is bound: it files report id of project projectID (on server
// serverID, "" for this Mac) as `orch findings send id` does, and answers the
// issue's URL. A Send that goes through lets automatic sends go again.
func (f *Findings) Send(serverID, projectID string, id int64) (string, error) {
	u, err := f.send(serverID, projectID, id)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	f.seen[findingKey(serverID, projectID, id)] = true
	f.paused = false
	f.mu.Unlock()
	return u, nil
}

// Dismiss is bound: it drops report id without sending it, as `orch findings
// dismiss id` does.
func (f *Findings) Dismiss(serverID, projectID string, id int64) error {
	if _, err := f.post(serverID, projectID, id, "dismiss"); err != nil {
		return codedErr("findings.dismiss_failed", fmt.Sprintf("Could not dismiss the report about orch from %s: %v", projectID, err),
			"project", projectID, "reason", err.Error())
	}
	f.mu.Lock()
	f.seen[findingKey(serverID, projectID, id)] = true
	f.mu.Unlock()
	return nil
}

// SetAutoSend is bound: it saves whether the app sends new reports by itself
// (Prefs.FindingsAutoSend, global, in desktop.json). Turning it on is the
// person acting: automatic sends paused by a failure go again.
func (f *Findings) SetAutoSend(on bool) error {
	f.mu.Lock()
	f.paused = false
	f.mu.Unlock()
	return f.projects.setFindingsAutoSend(on)
}

func (f *Findings) send(serverID, projectID string, id int64) (string, error) {
	u, err := f.post(serverID, projectID, id, "send")
	if err != nil {
		return "", codedErr("findings.send_failed",
			fmt.Sprintf("Could not send the report about orch from %s: %v. Check that gh is installed and signed in (gh auth status).", projectID, err),
			"project", projectID, "reason", err.Error())
	}
	return u, nil
}

// post is POST …/findings/<id>/<action> on the project's API; it answers the
// URL a send filed.
func (f *Findings) post(serverID, projectID string, id int64, action string) (string, error) {
	h, base := f.handler(serverID)
	if h == nil {
		return "", fmt.Errorf("server %s is not known here", serverID)
	}
	rec := f.do(h, http.MethodPost, base+findingsPath(projectID)+"/"+strconv.FormatInt(id, 10)+"/"+action)
	var body struct {
		URL    string `json:"url"`
		Detail string `json:"detail"` // the dashboard's refusal
		Error  string `json:"error"`  // the bridge's (codedBody)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusOK {
		reason := body.Detail
		if reason == "" {
			reason = body.Error
		}
		if reason == "" {
			reason = strings.TrimSpace(rec.Body.String())
		}
		if reason == "" {
			reason = http.StatusText(rec.Code)
		}
		return "", fmt.Errorf("%s", reason)
	}
	return body.URL, nil
}

// handler is where serverID's projects are served, and the prefix of their
// paths there.
func (f *Findings) handler(serverID string) (http.Handler, string) {
	if serverID == "" {
		return f.local, ""
	}
	if f.bridge == nil {
		return nil, ""
	}
	return f.bridge, "/r/" + url.PathEscape(serverID)
}

// findingsReadTimeout and findingsWriteTimeout bound one request, so a
// server that stops answering does not hold the watch tick: a send runs gh.
const (
	findingsReadTimeout  = 20 * time.Second
	findingsWriteTimeout = 2 * time.Minute
)

// do serves one request as the window's own: loopback, with the Host the
// app stamps (main.go assets), so the API's operator gate lets its writes
// through. A server's are stamped on the server (orch.http).
func (f *Findings) do(h http.Handler, method, path string) *httptest.ResponseRecorder {
	body, limit := bytes.NewReader(nil), findingsReadTimeout
	if method == http.MethodPost {
		body, limit = bytes.NewReader([]byte("{}")), findingsWriteTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, method, path, body)
	req.RemoteAddr = "127.0.0.1:0"
	req.Host = "localhost:0"
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func findingsPath(projectID string) string {
	return "/p/" + url.PathEscape(projectID) + "/api/findings"
}
