---
id: 20261214-daemon-chat-sessions-registry-kind-chat-d-chats
title: 'daemon chat sessions: registry kind chat, d.chats map, fake agent via init() and the daemon''s captured env'
area:
    - internal/workspace/daemon/**
    - internal/workspace/local/chat.go
    - internal/workspace/remote/chat.go
source: agent
task: F8.1.T1
created: "2026-12-14"
---

- A chat is a registry Entry with Kind "chat" and Term ""; Daemon.chats maps session id -> local Chats id, chatStreams holds the attach channels. Every place that ended sessions assumed terminals (Daemon.Close, control.go endSessions, sessions.go sessionsEnd), so each now branches on Kind "chat" -> d.endChat. A new session kind needs the same three branches.
- wire.Stream.Close only closes this side. The far side is never told. So a client detach from chat.attach does not reach the daemon, and the daemon closing streams on chat.close does not reach the client: the client's pump ends on its own detach or when the connection drops. F8.3's log plus chat.ack should replace this live-only path.
- remote agents/linkAgents embed unfilled{"agents"} the way orch does. TestUnfilledPartsAnswerProtocol still needs Err() on c.Agents().
- Test fake agent: attach_test.go owns TestMain, so chat_test.go uses an init() gated on ORCH_DAEMON_FAKE_AGENT. The daemon takes os.Environ() once in New (local.ProbeEnv), so t.Setenv the gate before startDaemon and clear it afterwards. The agent comes from .orchestrator/config.yaml acp.agents {fake: [os.Executable(), "-test.run=^$"]}. Local chats resolve argv[0] against the login env's PATH (exec otherwise uses the process PATH).
- `go fmt ./internal/workspace/...` rewrites a dozen unrelated files with this toolchain. Format only your own files.
