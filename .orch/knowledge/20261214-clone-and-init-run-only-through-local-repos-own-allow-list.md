---
id: 20261214-clone-and-init-run-only-through-local-repos-own-allow-list
title: git clone and git init run only through local.Repos' own allow-list, never gitSubcommands
kind: rule
area:
    - internal/workspace/local/git.go
    - internal/workspace/local/repos.go
    - internal/workspace/daemon/handlers_repo.go
    - desktop/newproject.go
tags:
    - git
    - security
    - remote
source: agent
created: "2026-12-14"
---
clone and init act outside any admitted folder (they make the folder that is admitted next), so they are NOT in gitSubcommands: checkGitArgs keeps refusing them for every GitService call, and a test (TestCloneAndInitAreNotInTheFolderAllowList) says so. They run only through Repos.argv in local/repos.go, which builds exactly `clone --quiet -- <url> <abs dest>` and `init --quiet -- <abs dest>`, with protocol.allow=never plus protocol.<p>.allow=always and GIT_ALLOW_PROTOCOL for https and ssh only, core.askPass= / SSH_ASKPASS= / GCM_INTERACTIVE=never / GIT_TERMINAL_PROMPT=0 and GIT_SSH_COMMAND="ssh -o BatchMode=yes" (no prompt of any kind; an unknown host fails). The URL passes checkCloneURL first (https://, ssh://, user@host:path; no leading "-", no "::", no file://, http://, git://, local path or password). The destination is made through an os.Root on the parent; a failed, timed-out or cancelled clone removes what it wrote. Tests that need a real clone add "file" to Repos.protocols inside package local (testRepos); production has no switch for it, so desktop and daemon tests fake Repos or check the file:// refusal. After a clone or create the caller admits the folder the usual way (Projects.Add, Servers.AddFolder → folders.sync); repo.* never touches the daemon's registry.
