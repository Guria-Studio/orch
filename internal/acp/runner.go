package acp

import (
	"os"
	"path/filepath"
)

// packageRunner reports whether argv runs a package: such a program takes
// packages and settings from the folder it starts in.
func packageRunner(argv []string) bool {
	switch filepath.Base(argv[0]) {
	case "npx", "bunx", "uvx":
		return true
	case "pnpm":
		return len(argv) > 1 && argv[1] == "dlx"
	}
	return false
}

// runnerDir is a folder of orch's for a package runner to start in: empty but
// for a package.json of its own. It is under the temporary folder, which a
// sandboxed bridge may already write.
func runnerDir() (string, error) {
	dir, err := os.MkdirTemp("", "orch-acp-")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}\n"), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}
