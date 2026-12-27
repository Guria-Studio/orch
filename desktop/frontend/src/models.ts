// The one door to the generated models. Types the desktop owns (Prefs,
// ServerInfo...) come from the desktop's bindings; the ones that moved to the
// workspace seam (Entry, GitStatus...) come from the workspace's. Import from
// here, never from the bindings' models files, so a type moving between the
// two does not touch its users.
export * from "../bindings/github.com/Guria-Studio/orch/desktop/models";
export * from "../bindings/github.com/Guria-Studio/orch/internal/workspace/models";

// A desktop type that is an alias of a workspace one (`type X = workspace.X`
// in Go) is generated in both files, the desktop's as `X = workspace$0.X`, and
// two `export *` naming the same member is an ambiguity tsc refuses (TS2308).
// Naming them here takes the workspace's, which the desktop's only re-points
// to. A new alias in desktop/seam_types.go (or beside its type) goes here too.
export type {
  AgentInfo,
  Caps,
  Checkout,
  CopyResult,
  DirList,
  DiscardFacts,
  Entry,
  FileContent,
  GitCommitResult,
  GitDiff,
  GitStatus,
  ImportResult,
  Opened,
  PathList,
  PromptBlock,
  SearchEvent,
  TaskDiffEntry,
  TaskDiffList,
  TaskDiffSides,
  TaskSource,
  WorktreeList,
  WriteResult,
} from "../bindings/github.com/Guria-Studio/orch/internal/workspace/models";

// The error reports' setting (desktop/telemetry.go).
export type { Setting as TelemetrySetting } from "../bindings/github.com/Guria-Studio/orch/internal/telemetry/choice/models";
