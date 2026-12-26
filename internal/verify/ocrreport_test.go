package verify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/Guria-Studio/orch/internal/contract"
)

func capture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "ocr", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// edited is a captured report with change applied to it.
func edited(t *testing.T, name string, change func(map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(capture(t, name), &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func comments(list ...map[string]any) func(map[string]any) {
	return func(m map[string]any) {
		all := []any{}
		for _, c := range list {
			all = append(all, c)
		}
		m["comments"] = all
	}
}

func comment(severity, content string) map[string]any {
	c := map[string]any{"path": "a.go", "content": content, "start_line": 3}
	if severity != "" {
		c["severity"] = severity
	}
	return c
}

func TestOCRReportRows(t *testing.T) {
	minor := comment("low", "a minor one")
	for _, tc := range []struct {
		name     string
		out      []byte
		exit     int
		gap      string
		findings int
		blocking int
	}{
		{"findings", capture(t, "findings.json"), 0, "", 9, 3},
		{"clean", capture(t, "clean.json"), 0, "", 0, 0},
		{"a tool that does not exist", capture(t, "unknown-tool.json"), 0, "", 0, 0},
		{"skipped", capture(t, "skipped.json"), 0, ocrReadNothing, 0, 0},
		{"no file reviewed", edited(t, "clean.json", func(m map[string]any) {
			m["summary"].(map[string]any)["files_reviewed"] = 0
		}), 0, ocrReadNothing, 0, 0},
		{"no key", capture(t, "no-key.json"), 1, ocrDidNotFinish, 0, 0},
		{"service down", capture(t, "unreachable.json"), 1, ocrDidNotFinish, 0, 0},
		{"not JSON", []byte("ocr: something broke"), 0, ocrDidNotFinish, 0, 0},
		{"JSON of something else", []byte(`{"ok":true}`), 0, ocrDidNotFinish, 0, 0},
		{"partial, budget, exit 0", edited(t, "partial-budget.json", comments(minor)), 0, ocrDidNotFinish, 1, 0},
		{"partial status alone", edited(t, "clean.json", func(m map[string]any) { m["status"] = "partial" }), 0, ocrDidNotFinish, 0, 0},
		{"partial manifest alone", edited(t, "clean.json", func(m map[string]any) {
			m["manifest"].(map[string]any)["terminal_state"] = "partial"
		}), 0, ocrDidNotFinish, 0, 0},
		{"failed manifest alone", edited(t, "clean.json", func(m map[string]any) {
			m["manifest"].(map[string]any)["terminal_state"] = "failed"
		}), 0, ocrDidNotFinish, 0, 0},
		{"budget exceeded alone", edited(t, "clean.json", func(m map[string]any) {
			m["summary"].(map[string]any)["budget_exceeded"] = true
		}), 0, ocrDidNotFinish, 0, 0},
		{"a code_comment call failed", capture(t, "comment-bad-shape.json"), 0, ocrDidNotFinish, 0, 0},
		{"exit 1 with a complete report", capture(t, "clean.json"), 1, ocrDidNotFinish, 0, 0},
		{"exit 1 with a critical comment", edited(t, "partial-provider.json", comments(minor, comment("critical", "boom"))), 1, "", 2, 1},
		{"partial with a high comment", edited(t, "partial-budget.json", comments(comment("high", "boom"))), 0, "", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := readOCRReport(tc.out, tc.exit)
			blocking := 0
			for _, f := range got.Findings {
				if f.Severity == "blocking" {
					blocking++
				}
			}
			if got.Gap != tc.gap || len(got.Findings) != tc.findings || blocking != tc.blocking {
				t.Errorf("gap %q, %d findings, %d blocking; want %q, %d, %d", got.Gap, len(got.Findings), blocking, tc.gap, tc.findings, tc.blocking)
			}
		})
	}
	if strings.Contains(ocrDidNotFinish+ocrReadNothing, ": ") {
		t.Error("a gap's words hold \": \", which ShortReviewReason cuts at")
	}
}

func TestOCRReportFindings(t *testing.T) {
	got := readOCRReport(capture(t, "findings.json"), 0)
	if got.SessionID != "00000000-0000-0000-0000-000000000000" {
		t.Errorf("session id %q", got.SessionID)
	}
	first := got.Findings[0]
	want := contract.VerifyFinding{Severity: "blocking", File: "store.go", Line: 10, Title: "high one", Detail: "high one", Level: "high", Category: "security"}
	i := slices.IndexFunc(got.Findings, func(f contract.VerifyFinding) bool { return f.Title == "high one" })
	if i < 0 || got.Findings[i] != want {
		t.Errorf("findings %+v lack %+v", got.Findings, want)
	}
	if first.Severity != "blocking" || got.Findings[len(got.Findings)-1].Severity != "minor" {
		t.Errorf("blocking findings are not first: %+v", got.Findings)
	}
	for _, f := range got.Findings {
		if f.Title == "no severity one" && (f.Level != "" || f.Severity != "minor") {
			t.Errorf("no severity: %+v", f)
		}
		if f.Title == "SQL injection: name is concatenated into the query." && !strings.Contains(f.Detail, "\nSecond line.") {
			t.Errorf("the detail lost its second line: %q", f.Detail)
		}
		for _, r := range f.Title + strings.ReplaceAll(f.Detail, "\n", "") + f.File {
			if unicode.IsControl(r) {
				t.Errorf("control character %U in %+v", r, f)
			}
		}
	}
	if i := slices.IndexFunc(got.Findings, func(f contract.VerifyFinding) bool { return f.File == "other.go" }); i < 0 || got.Findings[i].Line != 0 {
		t.Errorf("the unplaced finding about another file is not kept as it is: %+v", got.Findings)
	}
}

func TestOCRReportUnknownSeverityAndCaps(t *testing.T) {
	long := strings.Repeat("é", 3000)
	list := []map[string]any{comment("blocker", "odd\u202e one"), comment("", long)}
	for i := range 60 {
		list = append(list, comment("low", fmt.Sprintf("minor %d", i)))
	}
	list = append(list, comment("critical", "last and blocking"), comment("HIGH", "upper case"))
	got := readOCRReport(edited(t, "clean.json", comments(list...)), 0)
	if len(got.Findings) != maxOCRFindings {
		t.Fatalf("%d findings", len(got.Findings))
	}
	if got.Findings[0].Title != "last and blocking" || got.Findings[1].Title != "upper case" || got.Findings[1].Level != "high" {
		t.Errorf("the cap dropped or reordered the blocking ones: %+v", got.Findings[:2])
	}
	odd, big := got.Findings[2], got.Findings[3]
	if odd.Severity != "minor" || odd.Level != "" || odd.Title != "odd one" {
		t.Errorf("unknown severity or a bidi control: %+v", odd)
	}
	if n, m := utf8.RuneCountInString(big.Title), utf8.RuneCountInString(big.Detail); n != 120 || m != 2000 {
		t.Errorf("title %d and detail %d runes", n, m)
	}
}
