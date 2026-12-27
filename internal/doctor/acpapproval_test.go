package doctor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/acpgate"
)

func TestCheckACPApproval(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, ".orchestrator", "config.yaml")
	if err := os.WriteFile(cfg, []byte("acp:\n  agents:\n    fake: [fake-agent]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, ok := CheckACPApproval(ctx, root, cfg, nil); ok {
		t.Error("a project with no acp task has the check")
	}
	uses := []acpgate.Use{{Task: "A-1", Agent: "fake"}}
	c, ok := CheckACPApproval(ctx, root, cfg, uses)
	if !ok || c.Name != "acp.approval" || c.Status != StatusWarn ||
		!strings.Contains(c.Detail, "fake-agent") || !strings.Contains(c.Remediation, "orch approve acp fake") {
		t.Fatalf("unapproved: %v %+v", ok, c)
	}
	a, err := acpgate.Inspect(ctx, root, root, cfg, "fake")
	if err != nil {
		t.Fatal(err)
	}
	if err := acpgate.ApproveIn(ctx, root, cfg, "fake", a.Pin); err != nil {
		t.Fatal(err)
	}
	if c, _ = CheckACPApproval(ctx, root, cfg, uses); c.Status != StatusOK || c.Remediation != "" {
		t.Errorf("approved: %+v", c)
	}
}
