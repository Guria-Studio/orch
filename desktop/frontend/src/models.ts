// The one door to the generated models. Types the desktop owns (Prefs,
// ServerInfo...) come from the desktop's bindings; the ones that moved to the
// workspace seam (Entry, GitStatus...) come from the workspace's. Import from
// here, never from the bindings' models files, so a type moving between the
// two does not touch its users.
export * from "../bindings/github.com/Guria-Studio/orch/desktop/models";
export * from "../bindings/github.com/Guria-Studio/orch/internal/workspace/models";
