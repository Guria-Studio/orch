import { afterEach, describe, expect, it, vi } from "vitest";
import { setLanguage, t } from "./i18n";

vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../bindings/events", () => ({}));

const { turns, running, clock, splitPath, added, toolCategory, groupRuns, summarizeRun, runSentence, toolState, runState, toolLabel, formatDuration, turnStatus, isNearBottom, composerPlaceholder, sendBlockedReason, shouldEscStop } = await import("./chatView");
type Item = Parameters<typeof running>[0][number];

afterEach(() => setLanguage("en"));

const edit = (id: string, path: string, oldText: string, newText: string, status = "completed"): Item => ({
  kind: "tool", id, title: "Edit", status, body: [{ type: "diff", path, oldText, newText }],
});

describe("turns", () => {
  it("counts the lines a turn's edits added, per file, summing repeats", () => {
    const items: Item[] = [
      { kind: "user", text: "go" },
      edit("1", "/p/a.go", "", "x\ny\nz"),
      edit("2", "/p/a.go", "x\ny\nz", "x\nY\nz\nw"),
      edit("3", "/p/b.go", "k", "k\nl"),
      { kind: "agent", text: "done" },
    ];
    const [t] = turns(items);
    expect(t).toMatchObject({ start: 0, end: 4 });
    expect(t.changes.map((c) => [c.path, c.added, c.removed])).toEqual([["/p/a.go", 5, 1], ["/p/b.go", 1, 0]]);
    expect(added(t.changes)).toBe(6);
  });

  it("scopes changes to their own turn and ignores failed calls and plain tools", () => {
    const items: Item[] = [
      { kind: "user", text: "one" },
      edit("1", "a", "", "x"),
      { kind: "user", text: "two" },
      edit("2", "b", "", "y", "failed"),
      { kind: "tool", id: "3", title: "Run", status: "completed", body: [{ type: "text", text: "ok" }] },
    ];
    const ts = turns(items);
    expect(ts.map((t) => [t.start, t.end, t.changes.length])).toEqual([[0, 1, 1], [2, 4, 0]]);
  });

  it("is empty for no items", () => expect(turns([])).toEqual([]));
});

describe("running", () => {
  it("counts the unfinished tool calls since the last user message", () => {
    const items: Item[] = [
      edit("0", "a", "", "x", "in_progress"), // an earlier turn's
      { kind: "user", text: "go" },
      edit("1", "a", "", "x", "pending"),
      edit("2", "a", "", "x", "in_progress"),
      edit("3", "a", "", "x", "completed"),
    ];
    expect(running(items)).toBe(2);
  });
});

describe("clock / splitPath", () => {
  it("pads hours and minutes", () => expect(clock(new Date(2026, 0, 1, 9, 5).getTime())).toBe("09:05"));
  it("splits a path under the folder, and leaves others whole", () => {
    expect(splitPath("/r/src/a.go", "/r")).toEqual({ name: "a.go", dir: "src/" });
    expect(splitPath("/r/a.go", "/r/")).toEqual({ name: "a.go", dir: "" });
    expect(splitPath("/rx/a.go", "/r")).toEqual({ name: "a.go", dir: "/rx/" });
  });
});

const tool = (id: string, toolKind: string | undefined, status = "completed", title = "T" + id): Item => ({ kind: "tool", id, title, status, body: [], toolKind });
const perm = (done: boolean): Item => ({ kind: "permission", id: "p", title: "ok?", options: [], done });

describe("toolCategory", () => {
  it("maps ACP kinds, folding delete/move into edit and unknown into other", () => {
    expect(["read", "edit", "delete", "move", "search", "execute", "fetch", "think", "switch_mode", "weird", undefined].map(toolCategory)).toEqual([
      "read", "edit", "edit", "edit", "search", "execute", "fetch", "think", "other", "other", "other",
    ]);
  });
});

describe("groupRuns", () => {
  it("is empty for nothing and leaves a lone tool call alone", () => {
    expect(groupRuns([])).toEqual([]);
    expect(groupRuns([{ kind: "user", text: "x" }, tool("1", "read")])).toEqual([{ type: "item", index: 0 }, { type: "item", index: 1 }]);
  });
  it("folds consecutive tool calls, and breaks at any other item", () => {
    const items: Item[] = [{ kind: "user", text: "x" }, tool("1", "read"), tool("2", "read"), { kind: "agent", text: "a" }, tool("3", "edit"), tool("4", "edit"), tool("5", "edit")];
    expect(groupRuns(items)).toEqual([
      { type: "item", index: 0 }, { type: "run", indexes: [1, 2] }, { type: "item", index: 3 }, { type: "run", indexes: [4, 5, 6] },
    ]);
  });
  it("keeps a permission card inside the run it interrupts, but not a run of one tool", () => {
    expect(groupRuns([tool("1", "read"), perm(false), tool("2", "edit")])).toEqual([{ type: "run", indexes: [0, 1, 2] }]);
    expect(groupRuns([tool("1", "read"), perm(false)])).toEqual([{ type: "item", index: 0 }, { type: "item", index: 1 }]);
  });
});

describe("summarizeRun / runSentence", () => {
  it("counts per category in order of first use", () => {
    const s = summarizeRun([tool("1", "search"), tool("2", "read"), tool("3", "search"), tool("4", "read"), tool("5", "read"), tool("6", "edit")]);
    expect(s.counts).toEqual([{ category: "search", n: 2 }, { category: "read", n: 3 }, { category: "edit", n: 1 }]);
    expect(s.edited).toBe(true);
    expect(runSentence(s, false)).toBe("Searched 2 times, read 3 files and edited 1 file");
  });
  it("pluralises and treats a missing or unknown kind as other", () => {
    const s = summarizeRun([tool("1", undefined), tool("2", "zzz")]);
    expect(s.counts).toEqual([{ category: "other", n: 2 }]);
    expect(runSentence(s, false)).toBe("Used 2 other tools");
    expect(runSentence(summarizeRun([tool("1", "read"), tool("2", "execute")]), false)).toBe("Read 1 file and ran 1 command");
  });
  it("has a live variant while a call is unfinished", () => {
    const s = summarizeRun([tool("1", "read"), tool("2", "read", "in_progress"), tool("3", "search", "pending")]);
    expect(s.active).toBe(true);
    expect(runSentence(s, true)).toBe("Reading 2 files and searching 1 time…");
    expect(summarizeRun([tool("1", "read")]).active).toBe(false);
  });
  it("flags failed calls (not as edits) and pending permissions", () => {
    const s = summarizeRun([tool("1", "edit", "failed", "Edit a"), tool("2", "read"), perm(false), perm(true)]);
    expect(s.failed).toBe(1);
    expect(s.failedTitles).toEqual(["Edit a"]);
    expect(s.edited).toBe(false);
    expect(s.awaiting).toBe(1);
    expect(s.counts.map((c) => c.category)).toEqual(["edit", "read"]);
  });
  it("is stable when items are re-summarised", () => {
    const run = [tool("1", "read"), tool("2", "search")];
    expect(summarizeRun(run)).toEqual(summarizeRun([...run]));
  });
});

describe("toolState / runState", () => {
  it("reads an ACP status as running, completed or failed", () => {
    expect(["pending", "in_progress", "completed", "failed", "weird"].map(toolState)).toEqual(["running", "running", "completed", "failed", "running"]);
  });
  it("is running while a call of a live run is unfinished, then failed if any failed, else completed", () => {
    expect(runState(summarizeRun([tool("1", "read"), tool("2", "read", "in_progress"), tool("3", "edit", "failed")]), true)).toBe("running");
    expect(runState(summarizeRun([tool("1", "read"), tool("2", "edit", "failed")]), false)).toBe("failed");
    expect(runState(summarizeRun([tool("1", "read"), tool("2", "read")]), false)).toBe("completed");
    // a call left unfinished by a turn that ended does not keep the run running
    expect(runState(summarizeRun([tool("1", "read"), tool("2", "read", "pending")]), false)).toBe("completed");
  });
});

describe("toolLabel", () => {
  const label = (toolKind: string | undefined, title: string) => toolLabel({ kind: "tool", id: "1", title, status: "completed", body: [], toolKind });
  it("leads with the kind's verb and shows the title's argument in monospace", () => {
    expect(label("read", "Read /p/a.go")).toEqual({ verb: "Read", arg: "/p/a.go", mono: true });
    expect(label("execute", "`ls -la`")).toEqual({ verb: "Run", arg: "ls -la", mono: true });
    expect(label("execute", "wc -l note.txt")).toEqual({ verb: "Run", arg: "wc -l note.txt", mono: true });
    expect(label("edit", "Write /p/b.go")).toEqual({ verb: "Edit", arg: "/p/b.go", mono: true });
    expect(label("search", "grep foo")).toEqual({ verb: "Search", arg: "grep foo", mono: true });
  });
  it("shows the title alone, in the text font, for a call with no known kind", () => {
    expect(label(undefined, "Do a thing")).toEqual({ verb: "", arg: "Do a thing", mono: false });
    expect(label("think", "Plan next")).toEqual({ verb: "Think", arg: "Plan next", mono: false });
  });
  it("translates the verb", () => {
    setLanguage("es");
    expect(label("execute", "ls").verb).toBe("Ejecutar");
    setLanguage("pt");
    expect(label("read", "a.go").verb).toBe("Ler");
  });
});

describe("formatDuration", () => {
  it("rolls seconds into minutes and hours", () => {
    expect([0, 999, 1000, 12_400, 59_999, 60_000, 125_000, 3_599_000, 3_600_000, 3_725_000].map(formatDuration)).toEqual(["0s", "0s", "1s", "12s", "59s", "1m", "2m 5s", "59m 59s", "1h", "1h 2m"]);
  });
  it("gives nothing for a negative or non-finite span", () => {
    expect([-1, NaN, Infinity].map(formatDuration)).toEqual([undefined, undefined, undefined]);
  });
});

describe("turnStatus", () => {
  it("ticks while running, from the message's time", () => {
    expect(turnStatus({ at: 1000 }, true, 13_000)).toEqual({ state: "running", text: "Working for 12s" });
    expect(turnStatus({}, true, 13_000)).toEqual({ state: "running", text: "Working" });
  });
  it("settles by how the turn ended", () => {
    const u = (reason: string) => ({ at: 1000, end: { at: 13_000, reason } });
    expect(turnStatus(u("end_turn"), false, 99)).toEqual({ state: "ok", text: "Worked for 12s" });
    expect(turnStatus(u("cancelled"), false, 99)).toEqual({ state: "cancelled", text: "Interrupted after 12s" });
    expect(turnStatus(u("error"), false, 99)).toEqual({ state: "error", text: "Failed after 12s" });
    expect(turnStatus(u("max_tokens"), false, 99)).toEqual({ state: "stopped", text: "Stopped after 12s" });
  });
  it("omits the duration when a time is missing, and shows nothing for a turn with no recorded end", () => {
    expect(turnStatus({ end: { at: 5, reason: "end_turn" } }, false, 0)).toEqual({ state: "ok", text: "Worked" });
    expect(turnStatus({ at: 1 }, false, 0)).toBeNull();
  });
});

describe("isNearBottom", () => {
  it("is true within the threshold and false beyond it", () => {
    expect(isNearBottom(900, 100, 1000)).toBe(true);
    expect(isNearBottom(840, 100, 1000)).toBe(true); // 60 away
    expect(isNearBottom(800, 100, 1000)).toBe(false); // 100 away
    expect(isNearBottom(0, 100, 100)).toBe(true); // nothing to scroll
    expect(isNearBottom(500, 100, 1000, 500)).toBe(true);
  });
});

describe("composer helpers", () => {
  it("picks a placeholder from the state", () => {
    expect(composerPlaceholder({ hasConversation: true, busy: false, stopping: false })).toBe("Ask anything, @ to mention files, / for commands");
    expect(composerPlaceholder({ hasConversation: true, busy: true, stopping: false })).toBe("Working… press Esc to stop");
    expect(composerPlaceholder({ hasConversation: true, busy: true, stopping: true })).toBe("Stopping…");
    expect(composerPlaceholder({ hasConversation: false, busy: false, stopping: false })).toBe("Ask the agent to do something in this project");
    expect(composerPlaceholder({ hasConversation: false, busy: false, stopping: false, noAgent: true })).toBe("Select an agent to start");
  });
  it("says why Send is blocked", () => {
    expect(sendBlockedReason({ text: "hi", busy: false })).toBeUndefined();
    expect(sendBlockedReason({ text: "  ", busy: false })).toBe("Type a message");
    expect(sendBlockedReason({ text: "hi", busy: false, disabledReason: "Select an agent first" })).toBe("Select an agent first");
    expect(sendBlockedReason({ text: "hi", busy: true })).toBe("Wait for the agent to finish");
  });
  it("stops on Esc only with an empty draft and a running turn not already stopping", () => {
    const k = { key: "Escape", draft: "", busy: true, stopping: false, canStop: true, composing: false };
    expect(shouldEscStop(k)).toBe(true);
    expect(shouldEscStop({ ...k, draft: "x" })).toBe(false);
    expect(shouldEscStop({ ...k, draft: "  " })).toBe(true);
    expect(shouldEscStop({ ...k, busy: false })).toBe(false);
    expect(shouldEscStop({ ...k, stopping: true })).toBe(false);
    expect(shouldEscStop({ ...k, canStop: false })).toBe(false);
    expect(shouldEscStop({ ...k, composing: true })).toBe(false);
    expect(shouldEscStop({ ...k, key: "Enter" })).toBe(false);
  });
});

describe("in Spanish and Portuguese", () => {
  const one = summarizeRun([tool("1", "read"), tool("2", "search")]);
  const many = summarizeRun([tool("1", "read"), tool("2", "read"), tool("3", "read"), tool("4", "search"), tool("5", "search"), tool("6", "edit")]);
  const live = summarizeRun([tool("1", "read"), tool("2", "read", "in_progress"), tool("3", "search", "pending")]);
  const nbsp = (s: string) => s.replace(/\u00a0|\u202f/g, " ");

  it("says the tool run in each language, past and live, with one and many", () => {
    expect(runSentence(one, false)).toBe("Read 1 file and searched 1 time");
    expect(runSentence(many, false)).toBe("Read 3 files, searched 2 times and edited 1 file");
    setLanguage("es");
    expect(runSentence(one, false)).toBe("Leyó 1 archivo e hizo 1 búsqueda");
    expect(runSentence(many, false)).toBe("Leyó 3 archivos, hizo 2 búsquedas y editó 1 archivo");
    expect(runSentence(live, true)).toBe("Leyendo 2 archivos y haciendo 1 búsqueda…");
    setLanguage("pt");
    expect(runSentence(one, false)).toBe("Leu 1 arquivo e fez 1 busca");
    expect(runSentence(many, false)).toBe("Leu 3 arquivos, fez 2 buscas e editou 1 arquivo");
    expect(runSentence(live, true)).toBe("Lendo 2 arquivos e fazendo 1 busca…");
  });

  it("says how a turn went", () => {
    const u = (reason: string) => ({ at: 1000, end: { at: 126_000, reason } });
    setLanguage("es");
    expect(nbsp(turnStatus({ at: 1000 }, true, 13_000)!.text)).toBe("Trabajando durante 12s");
    expect(nbsp(turnStatus(u("end_turn"), false, 0)!.text)).toBe("Trabajó durante 2min 5s");
    expect(nbsp(turnStatus(u("cancelled"), false, 0)!.text)).toBe("Interrumpido tras 2min 5s");
    expect(turnStatus({ end: { at: 5, reason: "error" } }, false, 0)!.text).toBe("Falló");
    setLanguage("pt");
    expect(nbsp(turnStatus({ at: 1000 }, true, 13_000)!.text)).toBe("Trabalhando há 12 s");
    expect(nbsp(turnStatus(u("end_turn"), false, 0)!.text)).toBe("Trabalhou por 2 min 5 s");
    expect(nbsp(turnStatus(u("max_tokens"), false, 0)!.text)).toBe("Parado após 2 min 5 s");
  });

  it("words the composer's placeholder and Send's reason in Portuguese", () => {
    setLanguage("pt");
    expect(composerPlaceholder({ hasConversation: true, busy: false, stopping: false })).toBe("Pergunte qualquer coisa, @ para mencionar arquivos, / para comandos");
    expect(composerPlaceholder({ hasConversation: false, busy: false, stopping: false, noAgent: true })).toBe("Selecione um agente para começar");
    expect(sendBlockedReason({ text: " ", busy: false })).toBe("Digite uma mensagem");
  });

  it("counts the queue with its plural in each language", () => {
    const counts = [0, 1, 2].map((count) => t("chat.queue.title", { count }));
    expect(counts).toEqual(["0 queued messages", "1 queued message", "2 queued messages"]);
    setLanguage("es");
    expect([0, 1, 2].map((count) => t("chat.queue.title", { count }))).toEqual(["0 mensajes en cola", "1 mensaje en cola", "2 mensajes en cola"]);
    setLanguage("pt");
    expect([0, 1, 2].map((count) => t("chat.queue.title", { count }))).toEqual(["0 mensagens na fila", "1 mensagem na fila", "2 mensagens na fila"]);
  });
});

describe("groupRuns and shows", () => {
  it("keeps a show between two tool calls as its own segment, splitting them", () => {
    const tool = (id: string): Item => ({ kind: "tool", id, title: "Read", status: "completed", body: [] });
    const show = { kind: "show", id: "s1", shown: { id: "s1", component: "tasks", v: 1, at: "", source: "orch", data: {} } } as Item;
    expect(groupRuns([tool("a"), show, tool("b")])).toEqual([
      { type: "item", index: 0 },
      { type: "item", index: 1 },
      { type: "item", index: 2 },
    ]);
  });
  it("draws no hidden tool call", () => {
    const tool = (id: string, hidden?: boolean): Item => ({ kind: "tool", id, title: "Read", status: "completed", body: [], ...(hidden ? { hidden } : {}) }) as Item;
    expect(groupRuns([tool("a"), tool("b", true), tool("c")])).toEqual([{ type: "run", indexes: [0, 2] }]);
  });
});
