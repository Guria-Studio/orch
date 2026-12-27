package verify

// What Open Code Review prints (`ocr review --format json`), read into orch's
// findings. The captures of testdata/ocr are the contract: see its README.

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/guard"
)

// Why a run is no review, as what follows "ocr" in a review gap: orch's own
// words, with no ": " (contract.ShortReviewReason).
const (
	ocrDidNotFinish = " could not run or finish the review, check the key in orch's OCR settings and that its service is up"
	ocrReadNothing  = " had no file it reads in this change"
)

const (
	maxOCRFindings = 50
	maxOCRTitle    = 120 // runes
	maxOCRDetail   = 2000
)

// ocrReport is a run's outcome. With Gap set the run is no review, and
// Findings holds the minor ones it left.
type ocrReport struct {
	Findings       []contract.VerifyFinding
	Gap, SessionID string
}

// ocrJSON is the part of the report orch reads.
type ocrJSON struct {
	Status    string `json:"status"`
	SessionID string `json:"session_id"`
	Summary   struct {
		FilesReviewed  int  `json:"files_reviewed"`
		BudgetExceeded bool `json:"budget_exceeded"`
	} `json:"summary"`
	ToolCalls struct {
		FailureByTool map[string]int `json:"failure_by_tool"`
	} `json:"tool_calls"`
	Manifest struct {
		TerminalState string `json:"terminal_state"`
	} `json:"manifest"`
	Comments []struct {
		Path      string `json:"path"`
		Content   string `json:"content"`
		StartLine int    `json:"start_line"`
		Severity  string `json:"severity"`
		Category  string `json:"category"`
	} `json:"comments"`
}

// readOCRReport reads a run's stdout and exit code. A critical or high comment
// sends the work back however the run ended; without one, a run that did not
// finish whole, or that read nothing, is no review.
func readOCRReport(stdout []byte, exit int) ocrReport {
	var in ocrJSON
	if err := json.Unmarshal(stdout, &in); err != nil {
		return ocrReport{Gap: ocrDidNotFinish}
	}
	out := ocrReport{SessionID: in.SessionID}
	blocks := false
	for _, c := range in.Comments {
		f := contract.VerifyFinding{
			Severity: ci.SeverityMinor,
			File:     plain(c.Path, maxOCRDetail, ""),
			Line:     max(c.StartLine, 0), // 0: OCR could not place it
			Detail:   plain(c.Content, maxOCRDetail, "\n\t"),
			Category: plain(c.Category, maxOCRTitle, ""),
			// Asked of the words as written: the cut ones can hide it.
			HoldsSecret: !guard.MaySendBesidesExamples(c.Path, c.Content),
		}
		switch level := strings.ToLower(c.Severity); level {
		case "critical", "high":
			f.Level, f.Severity, blocks = level, ci.SeverityBlocking, true
		case "medium", "low":
			f.Level = level
		}
		title, _, _ := strings.Cut(strings.TrimSpace(c.Content), "\n")
		f.Title = plain(title, maxOCRTitle, "")
		out.Findings = append(out.Findings, f)
	}
	slices.SortStableFunc(out.Findings, func(a, b contract.VerifyFinding) int {
		return cmp.Compare(rank(a), rank(b))
	})
	out.Findings = out.Findings[:min(len(out.Findings), maxOCRFindings)]

	state := in.Manifest.TerminalState
	switch {
	case blocks:
	case in.Status == "skipped" || state == "skipped":
		out.Gap = ocrReadNothing
		if exit != 0 {
			out.Gap = ocrDidNotFinish
		}
	case exit != 0 || in.Status != "complete" || state != "complete" ||
		in.Summary.BudgetExceeded || in.ToolCalls.FailureByTool["code_comment"] > 0:
		out.Gap = ocrDidNotFinish
	case in.Summary.FilesReviewed == 0:
		out.Gap = ocrReadNothing
	}
	return out
}

func rank(f contract.VerifyFinding) int {
	if f.Severity == ci.SeverityBlocking {
		return 0
	}
	return 1
}

// plain is s without control characters, those of keep apart, or the ones
// that reorder text on a screen, cut to limit runes.
func plain(s string, limit int, keep string) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsControl(r) && !strings.ContainsRune(keep, r) || unicode.Is(unicode.Bidi_Control, r) {
			continue
		}
		if n++; n > limit {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}
