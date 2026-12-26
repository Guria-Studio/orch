package ocrtool

import (
	"path/filepath"

	"github.com/Guria-Studio/orch/internal/approvals"
)

// Home is the OCR_HOME orch runs Open Code Review with, ~/.orch/ocr. It is
// orch's own, so nobody's MCP servers, provider address or global rules reach
// a run of orch; the person sets the key there, and orch never reads what it
// holds.
func Home() (string, error) {
	dir, err := approvals.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ocr"), nil
}
