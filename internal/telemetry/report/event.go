package report

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/findings"
)

const other = "other"

// The words a report can hold, in the order of their constants.
var (
	componentNames = []string{other, "cli", "server", "dashboard", "app", "window"}
	kindNames      = []string{other, "panic", "nil_dereference", "index_out_of_range", "slice_out_of_range",
		"nil_map_write", "concurrent_map_access", "type_assertion", "divide_by_zero", "stack_overflow",
		"out_of_memory", "deadlock", "unexpected_signal", "js_error", "js_type_error", "js_reference_error",
		"js_range_error", "js_syntax_error", "js_unhandled_rejection", "js_render_error", "start_failed",
		"update_check", "update_download", "update_verify", "update_install", "update_replace"}
	codeNames = []string{other, "config", "tasks", "missing_agent", "no_session", "git", "database", "sandbox",
		"network", "disk", "checksum", "cancelled", "team", "signature", "gatekeeper", "gatekeeper_off",
		"version", "system", "self_check"}
	osNames   = []string{"darwin", "linux", "windows", other}
	archNames = []string{"amd64", "arm64", other}
)

var (
	// reVersion is a released version. A build between releases is "other".
	reVersion = regexp.MustCompile(`^v?\d{1,4}\.\d{1,4}\.\d{1,4}(?:-rc\.?\d{1,3})?$`)
	reID      = regexp.MustCompile(`^[0-9a-f]{32}$`)
	rePath    = regexp.MustCompile(`^(?:[A-Za-z0-9_-]+/)+[A-Za-z0-9_-]+\.go$`)
)

// event is the whole report: a field added here is sent, so it must be one the
// person was told about (TestOnlyAllowedKeys).
type event struct {
	EventID     string    `json:"event_id"`
	Timestamp   string    `json:"timestamp"`
	Platform    string    `json:"platform"`
	Release     string    `json:"release"`
	Environment string    `json:"environment"`
	Level       string    `json:"level"`
	User        *user     `json:"user,omitempty"`
	Tags        tags      `json:"tags"`
	Exception   exception `json:"exception"`
	Fingerprint []string  `json:"fingerprint"`
}

type user struct {
	ID string `json:"id"`
}

type tags struct {
	Component string `json:"component"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Code      string `json:"code"`
}

type exception struct {
	Values []value `json:"values"`
}

type value struct {
	Type       string      `json:"type"`
	Stacktrace *stacktrace `json:"stacktrace,omitempty"`
}

type stacktrace struct {
	Frames []wireFrame `json:"frames"`
}

type wireFrame struct {
	Function string `json:"function,omitempty"`
	Filename string `json:"filename"`
	Lineno   int    `json:"lineno"`
	Colno    int    `json:"colno,omitempty"`
}

func name(names []string, i uint8) string {
	if int(i) < len(names) {
		return names[i]
	}
	return other
}

func oneOf(names []string, s string) string {
	if slices.Contains(names, s) {
		return s
	}
	return other
}

func release(version string) string {
	if reVersion.MatchString(version) {
		return version
	}
	return other
}

func newEvent(f Failure, version string, at time.Time) (event, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return event{}, err
	}
	e := event{
		EventID:     hex.EncodeToString(id),
		Timestamp:   at.UTC().Format(time.RFC3339),
		Platform:    "go",
		Release:     release(version),
		Environment: "production",
		Level:       "error",
		Tags: tags{
			Component: name(componentNames, uint8(f.Component)),
			OS:        oneOf(osNames, runtime.GOOS),
			Arch:      oneOf(archNames, runtime.GOARCH),
			Code:      name(codeNames, uint8(f.Code)),
		},
		Exception: exception{Values: []value{{Type: name(kindNames, uint8(f.Kind))}}},
	}
	if f.Component == Window {
		e.Platform = "javascript"
	}
	mainDir := "cmd/orch"
	if f.Component == App || f.Component == Window {
		mainDir = "desktop"
	}
	var frames []wireFrame
	// Sentry's order: the innermost frame last.
	for _, fr := range slices.Backward(f.Stack.frames) {
		file := fr.file
		if fr.function != "" {
			file = path.Join(packageDir(fr.function, mainDir), file)
		}
		frames = append(frames, wireFrame{Function: fr.function, Filename: file, Lineno: fr.line, Colno: fr.col})
	}
	if frames != nil {
		e.Exception.Values[0].Stacktrace = &stacktrace{frames}
	}
	e.Fingerprint = []string{e.fingerprint()}
	return e, nil
}

// packageDir is where in the repository a function's package is.
func packageDir(function, mainDir string) string {
	rest, ok := strings.CutPrefix(function, "github.com/Guria-Studio/orch/")
	if !ok {
		return mainDir
	}
	dir, _, _ := strings.Cut(rest, ".")
	return dir
}

// fingerprint is what makes two reports the same error. Go's line numbers are
// left out, so it outlives a release; the window has nothing but positions.
func (e event) fingerprint() string {
	v := e.Exception.Values[0]
	h := fmt.Sprintln(e.Tags.Component, v.Type, e.Tags.Code)
	if v.Stacktrace != nil {
		for _, f := range v.Stacktrace.Frames {
			if f.Function == "" {
				h += fmt.Sprintln(f.Filename, f.Lineno, f.Colno)
			} else {
				h += fmt.Sprintln(f.Function)
			}
		}
	}
	sum := sha256.Sum256([]byte(h))
	return hex.EncodeToString(sum[:16])
}

// valid reports whether every value of a report read from disk is still one
// this package writes.
func (e event) valid() bool {
	in := slices.Contains[[]string, string]
	_, err := time.Parse(time.RFC3339, e.Timestamp)
	if err != nil || !reID.MatchString(e.EventID) || e.Platform != "go" && e.Platform != "javascript" ||
		e.Release != release(e.Release) || e.Environment != "production" || e.Level != "error" || e.User != nil ||
		!in(componentNames, e.Tags.Component) || !in(osNames, e.Tags.OS) || !in(archNames, e.Tags.Arch) ||
		!in(codeNames, e.Tags.Code) || len(e.Exception.Values) != 1 || !in(kindNames, e.Exception.Values[0].Type) ||
		len(e.Fingerprint) != 1 || e.Fingerprint[0] != e.fingerprint() {
		return false
	}
	st := e.Exception.Values[0].Stacktrace
	if st == nil {
		return true
	}
	return len(st.Frames) <= maxFrames && !slices.ContainsFunc(st.Frames, func(f wireFrame) bool {
		if f.Function == "" {
			return !reAsset.MatchString(f.Filename)
		}
		return !reFunction.MatchString(f.Function) || !rePath.MatchString(f.Filename)
	})
}

// envelope is the bytes that are sent: a header, the item's header and the
// event, a line each. It fails when the redaction of agents' findings finds
// anything: a report that needed cleaning is not sent at all.
func (e event) envelope() ([]byte, bool) {
	body, err := json.Marshal(e)
	if err != nil {
		return nil, false
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "{\"event_id\":%q}\n{\"type\":\"event\",\"length\":%d}\n%s\n", e.EventID, len(body), body)
	if findings.Redact(b.String(), "") != b.String() {
		return nil, false
	}
	return b.Bytes(), true
}
