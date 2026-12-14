---
id: 20261214-agent-confinement-over-raw-wire-which-agent-meth
title: 'Agent confinement over raw wire: which agent methods the daemon serves and how refusals look'
area:
    - internal/workspace/daemon/**
    - internal/workspace/local/chat.go
    - internal/workspace/local/agents.go
    - internal/workspace/local/prompt.go
tags:
    - confinement
    - agents
    - daemon
    - D20
source: agent
task: F8.2.T4
created: "2026-12-14"
---

- internal/workspace/daemon/confine_agents_test.go is the agent half of the raw-RPC confinement suite. Every folder it tries holds a config.yaml naming the test binary as agent "fake". fakeAgent's pid file (fakePIDEnv) is the marker that shows an agent process started.
- Since F8.2.T4 the daemon serves agents.ids, agents.list and chat.sendBlocks (handlers_chat.go). Before that they answered -32601, which no confinement check could tell apart from a refusal. A method that is only named in wire/methods.go is NOT served.
- Agents.Open/IDs/List all call Chats.admitDir before doing anything else. List used to answer remote.protocol "not implemented" without admitting the folder; check admission first on any new stub too.
- Folder refusals come back coded: files.not_added, and files.not_a_worktree for a symlink under <P>.worktrees. A mention that leaves the folder (prompt.go) is a PLAIN error ("a mention must be a path inside the folder" / os.Root "path escapes from parent"), like rel escapes in Files. Giving it a code would also need a frontend translation.
- The remote client does not call agents.ids/list/sendBlocks yet (desktop ConnectedAgents goes through h.Agents().List of the remote host).
