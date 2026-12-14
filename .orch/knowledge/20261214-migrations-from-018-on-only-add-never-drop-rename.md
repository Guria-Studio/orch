---
id: 20261214-migrations-from-018-on-only-add-never-drop-rename
title: Migrations from 018 on only add; never drop, rename or add NOT NULL without a default
kind: rule
area:
    - internal/state/migrations/**
tags:
    - state
    - migrations
    - compatibility
source: operator
created: "2026-12-14"
---

A migration from 018 on never drops or renames a table or column, and never adds a `NOT NULL` column without a `DEFAULT`. Add a table, add a column (`NOT NULL DEFAULT ''` is fine), add an index, or normalise values.

Why (decision D9 of docs/arch/002-remote-workspace.md, rule 3): an upgrade never stops a run. `state.Open` migrates a database up while an older `orch run` still holds it, and that run keeps issuing the statements it was built with. A dropped or renamed column breaks its SELECTs and UPDATEs; a new NOT NULL column with no default makes its INSERTs fail. Children of the run (`orch mcp`, `orch task-status`) resolve the newest orch, but the run itself stays on its old binary. The other direction is already refused ("newer than this orch knows").

`TestMigrationsStayForwardCompatible` in internal/state/migrate_compat_test.go enforces it; migrations 001–017 are frozen and exempt. If a schema really must change shape, add the new column or table, keep writing the old one for a release, and drop it only by a decision that supersedes D9.
