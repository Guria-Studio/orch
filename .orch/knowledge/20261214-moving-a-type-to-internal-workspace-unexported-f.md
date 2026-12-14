---
id: 20261214-moving-a-type-to-internal-workspace-unexported-f
title: 'Moving a type to internal/workspace: unexported fields, methods and unkeyed literals break'
area:
    - desktop/*.go
    - internal/workspace/**
source: agent
task: F6.1.T1
created: "2026-12-14"
---

Aliasing a desktop type to workspace.X (type X = workspace.X) breaks three things: unexported fields (GitHunk.raw became Raw with json:"-", tests use .Raw), methods on the type (TaskSource.asError became taskSourceError(s)), and unkeyed struct literals in tests (go vet composites flags them for imported types, so key them). Making Files/Git/Search non-empty interfaces also needs remote.unfilled to implement them (internal/workspace/remote/unfilled.go). Regenerating bindings needs `wails3 generate bindings -clean=true -ts -i` in desktop/; the sandbox may refuse to run the wails3 binary, and `go run` of it fails on go.sum.
