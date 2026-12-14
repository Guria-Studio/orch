---
id: 20261214-chatservice-now-admits-local-folders-tests-must
title: 'ChatService now admits local folders: tests must call admitChat(t, c, root)'
area:
    - desktop/chat*.go
    - desktop/*_test.go
source: agent
task: F8.1.T2
created: "2026-12-14"
---

ChatService.Open/Agents/ConnectedAgents admit a local dir through Files.open (c.projects) and refuse with files.not_added; a service with nil projects admits nothing. Tests build one with newChatService() then admitChat(t, c, root) (chat_test.go: temp HOME, Projects.Add, c.dir under that HOME). Remote chats need fakeOnPath(t) BEFORE searchServers(t), because the in-process daemon captures env when it is built. The router refuses an unsaved server with files.not_added (not remote.bad_target) for folders. wails3 may be refused by the sandbox: bindings can be hand-edited, method ids are FNV-32a of "main.ChatService.<Method>".
