package local

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// RequireTrusted is a host's ChatOptions.Approve: a folder's own agent
// command (acp.agents) starts only when the start's context carries that
// exact command as allowed (workspace.WithTrustedCommand), which the Mac
// sends with agents.open once the person allowed it (desktop/agenttrust.go).
// A server has no one to ask, and a repository cloned there names any program
// it likes for any agent id. Otherwise it is agent.untrusted_command
// {agent, folder, argv, files}: argv and files are JSON arrays (a word may
// hold a newline), files being FolderFiles. The Mac shows them and asks.
func RequireTrusted(ctx context.Context, dir, agent string, argv []string) error {
	if t := workspace.TrustedCommand(ctx); len(t) > 0 && slices.Equal(t, argv) {
		return nil
	}
	words, _ := json.Marshal(argv)
	kv := []string{"agent", agent, "folder", dir, "argv", string(words)}
	if files := FolderFiles(dir, argv); len(files) > 0 {
		b, _ := json.Marshal(files)
		kv = append(kv, "files", string(b))
	}
	text := fmt.Sprintf("this folder's config runs %q as the agent %s: allow it before it starts", argv, agent)
	return workspace.NewCoded("agent.untrusted_command", text, kv...)
}

// FolderFiles is the files in dir that argv runs or reads as a word of its
// own: a program given by a path (./scripts/acp.sh, scripts/acp.sh: a bare
// name is looked up on PATH, not in the folder) and any later word that names
// a regular file there (node agent.js, bash x.sh, env node ./agent.js). The
// agent runs with dir as its working directory, so a relative word is
// relative to dir; an absolute one counts only inside dir. Words that start
// with "-" are not read. Allowing the command trusts these files as they are
// whenever it starts, and a git pull can change them without a new question.
func FolderFiles(dir string, argv []string) []string {
	var files []string
	for i, a := range argv {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		if i == 0 && !filepath.IsAbs(a) && !strings.ContainsRune(a, '/') && !strings.ContainsRune(a, filepath.Separator) {
			continue
		}
		p := filepath.Clean(a)
		if filepath.IsAbs(p) {
			rel, err := filepath.Rel(dir, p)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
		} else {
			p = filepath.Join(dir, p)
		}
		if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() || slices.Contains(files, p) {
			continue
		}
		files = append(files, p)
	}
	return files
}
