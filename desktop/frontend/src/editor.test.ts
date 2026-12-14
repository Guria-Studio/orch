import { describe, expect, it } from "vitest";
import { initialServers, serversReducer } from "./servers";
import { bufferReadOnly, saveRequest, docReducer, dirtyKeys, draftOf, dropDraft, editable, inTaskWorktree, keepDraft, languageFor, openingText, subscribeDrafts, writeOutcome, type Doc, type LanguageInfo } from "./editor";

// A slice of what monaco.languages.getLanguages() returns.
const langs: LanguageInfo[] = [
  { id: "plaintext", extensions: [".txt"] },
  { id: "typescript", extensions: [".ts", ".tsx", ".cts", ".mts"] },
  { id: "javascript", extensions: [".js", ".jsx", ".mjs"], filenames: ["jakefile"] },
  { id: "dockerfile", extensions: [".dockerfile"], filenames: ["Dockerfile"] },
  { id: "json", extensions: [".json", ".jsonc", ".code-workspace"] },
  { id: "go", extensions: [".go"] },
  { id: "ini", extensions: [".properties", ".gitconfig", ".cfg", ".conf", ".directory"] },
  { id: "shell", extensions: [".sh", ".bash"] },
];

describe("languageFor", () => {
  it("matches the extension, ignoring case", () => {
    expect(languageFor("src/App.tsx", langs)).toBe("typescript");
    expect(languageFor("main.GO", langs)).toBe("go");
    expect(languageFor("deploy.sh", langs)).toBe("shell");
  });
  it("matches a whole file name before an extension", () => {
    expect(languageFor("build/Dockerfile", langs)).toBe("dockerfile");
    expect(languageFor("dockerfile", langs)).toBe("dockerfile");
  });
  it("prefers the longest extension that fits", () => {
    expect(languageFor("orch.code-workspace", langs)).toBe("json");
  });
  it("is plaintext for what no language claims, or no extension", () => {
    expect(languageFor("notes.xyz", langs)).toBe("plaintext");
    expect(languageFor("Makefile", langs)).toBe("plaintext");
    expect(languageFor(".tsx", [])).toBe("plaintext");
  });
  it("treats a dotfile's name as a name, not as nothing", () => {
    expect(languageFor(".gitconfig", langs)).toBe("ini");
  });
});

describe("editable", () => {
  it("edits text the window was sent whole", () => {
    expect(editable({ binary: false, truncated: false })).toBe(true);
  });
  it("leaves binary and truncated files read-only", () => {
    expect(editable({ binary: true, truncated: false })).toBe(false);
    expect(editable({ binary: false, truncated: true })).toBe(false);
  });
});

describe("inTaskWorktree", () => {
  it("sees a file in a task's worktree beside the project", () => {
    expect(inTaskWorktree("/work/app.worktrees/T1", "src/a.ts")).toBe(true);
    expect(inTaskWorktree("/work", "app.worktrees/T-12/README.md")).toBe(true);
  });
  it("sees the legacy layout inside the project", () => {
    expect(inTaskWorktree("/work/app", ".worktrees/T1/a.go")).toBe(true);
  });
  it("is false for the project itself and the worktrees folder alone", () => {
    expect(inTaskWorktree("/work/app", "src/a.ts")).toBe(false);
    expect(inTaskWorktree("/work", "app.worktrees/notes.md")).toBe(false);
    expect(inTaskWorktree("/dev/orch-worktrees/ide", "a.go")).toBe(false);
  });
});

describe("docReducer", () => {
  const loaded: Doc = docReducer({ version: "", save: { kind: "idle" } }, { type: "loaded", version: "v1" });

  it("saves, then keeps the version written", () => {
    const saving = docReducer(loaded, { type: "save" });
    expect(saving.save.kind).toBe("saving");
    expect(docReducer(saving, writeOutcome({ conflict: false, version: "v2" }))).toEqual({ version: "v2", save: { kind: "idle" } });
  });
  it("turns a refused write into a conflict carrying the disk's version", () => {
    const c = docReducer(docReducer(loaded, { type: "save" }), writeOutcome({ conflict: true, version: "v9" }));
    expect(c).toEqual({ version: "v1", save: { kind: "conflict", disk: "v9" } });
  });
  it("ignores a second save while one runs", () => {
    const saving = docReducer(loaded, { type: "save" });
    expect(docReducer(saving, { type: "save" })).toBe(saving);
  });
  it("keeps the error until dismissed or saved again", () => {
    const failed = docReducer(docReducer(loaded, { type: "save" }), { type: "failed", message: "disk full" });
    expect(failed.save).toEqual({ kind: "error", message: "disk full" });
    expect(docReducer(failed, { type: "dismiss" }).save.kind).toBe("idle");
    expect(docReducer(failed, { type: "save" }).save.kind).toBe("saving");
  });
  it("reloading clears a conflict with the disk's version", () => {
    const c = docReducer(loaded, writeOutcome({ conflict: true, version: "v9" }));
    expect(docReducer(c, { type: "loaded", version: "v9" })).toEqual({ version: "v9", save: { kind: "idle" } });
  });
});

describe("openingText", () => {
  it("is the unsaved draft when there is one, even an emptied one", () => {
    try {
      keepDraft("file:/r:o.ts", { text: "edited", base: "v1" });
      expect(openingText("file:/r:o.ts", "on disk")).toBe("edited");
      keepDraft("file:/r:o.ts", { text: "", base: "v1" });
      expect(openingText("file:/r:o.ts", "on disk")).toBe("");
    } finally {
      dropDraft("file:/r:o.ts"); // the drafts are one module-wide map
    }
  });
  it("is the file's text otherwise", () => {
    expect(openingText("file:/r:none.ts", "on disk")).toBe("on disk");
  });
});

describe("drafts", () => {
  it("keeps unsaved text by tab and tells only when the set changes", () => {
    let calls = 0;
    const off = subscribeDrafts(() => calls++);
    keepDraft("file:/r:a.ts", { text: "x", base: "v1" });
    keepDraft("file:/r:a.ts", { text: "xy", base: "v1" }); // a keystroke: no new notice
    expect(calls).toBe(1);
    expect(dirtyKeys().has("file:/r:a.ts")).toBe(true);
    expect(draftOf("file:/r:a.ts")).toEqual({ text: "xy", base: "v1" });
    const before = dirtyKeys();
    dropDraft("file:/r:a.ts");
    dropDraft("file:/r:a.ts");
    expect(calls).toBe(2);
    expect(dirtyKeys()).not.toBe(before); // a new snapshot for useSyncExternalStore
    expect(dirtyKeys().size).toBe(0);
    expect(draftOf("file:/r:a.ts")).toBeUndefined();
    off();
  });
});

describe("remote buffers offline (D23)", () => {
  const root = "remote://ab12cd34/srv/app";
  const key = "file:remote://ab12cd34/srv/app:o.ts";
  const at = (state: string) =>
    serversReducer(initialServers, { id: "ab12cd34", name: "box", target: "u@h", state, step: "", progress: 0, lastContact: "t0", os: "", arch: "", home: "" });
  const file = { binary: false, truncated: false };

  it("stays dirty with its text through offline and back", () => {
    keepDraft(key, { text: "edited", base: "v1" });
    for (const state of ["reconnecting", "offline", "connected"]) {
      expect(bufferReadOnly(file, root, at(state))).toBe(state !== "connected");
      expect(dirtyKeys().has(key)).toBe(true);
      expect(draftOf(key)).toEqual({ text: "edited", base: "v1" });
    }
    dropDraft(key);
  });
  it("is read-only while offline and editable again when connected", () => {
    expect(bufferReadOnly(file, root, at("offline"))).toBe(true);
    expect(bufferReadOnly(file, root, at("reconnecting"))).toBe(true);
    expect(bufferReadOnly(file, root, at("connected"))).toBe(false);
    expect(bufferReadOnly(file, "/Users/me/app", initialServers)).toBe(false);
    expect(bufferReadOnly({ binary: true, truncated: false }, root, at("connected"))).toBe(true);
  });
  it("refuses a save while offline and keeps the draft", () => {
    keepDraft(key, { text: "edited", base: "v1" });
    expect(saveRequest(key, root, at("offline"))).toMatchObject({ ok: false, action: "save", code: "remote.offline" });
    expect(draftOf(key)?.text).toBe("edited");
    dropDraft(key);
  });
  it("saves after reconnect with the old base, so the conflict check runs", () => {
    keepDraft(key, { text: "edited", base: "v1" });
    expect(saveRequest(key, root, at("connected"))).toEqual({ ok: true, text: "edited", base: "v1" });
    // The file changed on the server meanwhile: Files.Write answers a conflict.
    let doc: Doc = { version: "v1", save: { kind: "idle" } };
    doc = docReducer(doc, { type: "save" });
    doc = docReducer(doc, writeOutcome({ conflict: true, version: "v2" }));
    expect(doc.save).toEqual({ kind: "conflict", disk: "v2" });
    expect(draftOf(key)?.text).toBe("edited");
    dropDraft(key);
  });
  it("has no request without a draft", () => {
    expect(saveRequest("file:none", root, at("connected"))).toBeUndefined();
  });
});
