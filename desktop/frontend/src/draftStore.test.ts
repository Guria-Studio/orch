import { beforeEach, describe, expect, it, vi } from "vitest";
import type { DraftList, SavedDraft } from "./models";
import type { Scheduler, ToastInput } from "./toasts";

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Drafts: {} }));

// The drafts are one module-wide map that every store made listens to, so
// each test has its own copy of both modules.
let editor: typeof import("./editor");
let createDraftStore: typeof import("./draftStore").createDraftStore;
beforeEach(async () => {
  vi.resetModules();
  editor = await import("./editor");
  ({ createDraftStore } = await import("./draftStore"));
});

// A clock the test moves by hand.
function fakeScheduler() {
  let now = 0;
  let queued: { at: number; fn: () => void }[] = [];
  const scheduler: Scheduler = {
    after(ms, fn) {
      const job = { at: now + ms, fn };
      queued.push(job);
      return () => void (queued = queued.filter((j) => j !== job));
    },
  };
  const tick = async (ms: number) => {
    now += ms;
    const due = queued.filter((j) => j.at <= now);
    queued = queued.filter((j) => !due.includes(j));
    due.forEach((j) => j.fn());
    await settle();
  };
  return { scheduler, tick };
}

// Lets every promise already answered run its callbacks.
const settle = async () => {
  for (let i = 0; i < 20; i++) await Promise.resolve();
};

const ROOT = "/w/a";
const key = (path: string, root = ROOT) => `file:${root}:${path}`;
const type = (path: string, text: string, root = ROOT) => editor.keepDraft(key(path, root), { root, path, text, base: "v1" });
const saved = (path: string, text: string, root = ROOT): SavedDraft => ({ root, path, text, base: "v0", savedAt: "2026-12-25T10:00:00Z" });
const refused = (code: string, path: string) => Object.assign(new Error(`refused ${path}`), { cause: { code, params: { path } } });

// A store over a Go side that answers when the test says so. calls holds what
// was sent, as "keep <path>=<text>" and "drop <path>".
function setup(list: () => Promise<DraftList> = async () => ({ drafts: [], movedTo: "" })) {
  const calls: string[] = [];
  const waiting: { resolve: () => void; reject: (err: unknown) => void }[] = [];
  const sent: SavedDraft[] = [];
  const call = (what: string) => {
    calls.push(what);
    return new Promise<void>((resolve, reject) => waiting.push({ resolve, reject }));
  };
  const List = vi.fn(list);
  const api = {
    List,
    Keep: (d: SavedDraft) => (sent.push(d), call(`keep ${d.path}=${d.text}`)),
    Drop: (_root: string, path: string) => call(`drop ${path}`),
  };
  const clock = fakeScheduler();
  const reports: ToastInput[] = [];
  const store = createDraftStore({ api, scheduler: clock.scheduler, report: (r) => reports.push(r) });
  const answer = async (err?: unknown) => {
    const c = waiting.shift();
    if (!c) throw new Error("no call is waiting for its answer");
    if (err) c.reject(err);
    else c.resolve();
    await settle();
  };
  return { store, calls, sent, List, reports, tick: clock.tick, answer, waiting };
}

// The same, once the start is over.
async function started(list?: () => Promise<DraftList>) {
  const s = setup(list);
  await s.store.restore();
  return s;
}

describe("sending the drafts", () => {
  it("sends the first keystroke at once, and ten more in 500 ms as one Keep with the last text", async () => {
    const s = await started();
    type("a.ts", "0");
    expect(s.calls).toEqual(["keep a.ts=0"]); // in the same turn
    expect(s.sent[0]).toEqual({ root: ROOT, path: "a.ts", text: "0", base: "v1", savedAt: "" });
    await s.answer();
    for (let i = 1; i <= 10; i++) {
      type("a.ts", String(i));
      await s.tick(40);
    }
    expect(s.calls).toEqual(["keep a.ts=0"]);
    await s.tick(99);
    expect(s.calls).toHaveLength(1);
    await s.tick(1);
    expect(s.calls).toEqual(["keep a.ts=0", "keep a.ts=10"]);
    await s.answer();
    await s.tick(5000);
    expect(s.calls).toHaveLength(2); // nothing new to say
  });

  it("ends with the last text when Keep takes longer than the pause", async () => {
    const s = await started();
    type("a.ts", "1");
    type("a.ts", "2");
    await s.tick(600);
    expect(s.calls).toEqual(["keep a.ts=1"]); // one call in flight at a time
    type("a.ts", "3");
    await s.answer();
    expect(s.calls).toEqual(["keep a.ts=1", "keep a.ts=3"]);
  });

  it("does not make a file wait for another's pause", async () => {
    const s = await started();
    type("a.ts", "1");
    await s.answer();
    type("a.ts", "2");
    type("b.ts", "1");
    expect(s.calls).toEqual(["keep a.ts=1", "keep b.ts=1"]);
  });

  it("sends a drop after the Keep in flight, and no Keep follows", async () => {
    const s = await started();
    type("a.ts", "1");
    type("a.ts", "2");
    editor.dropDraft(key("a.ts"));
    expect(s.calls).toEqual(["keep a.ts=1"]);
    await s.answer();
    expect(s.calls).toEqual(["keep a.ts=1", "drop a.ts"]);
    await s.answer();
    await s.tick(5000);
    expect(s.calls).toHaveLength(2);
  });

  describe("a drop that failed, whose text is still in the file", () => {
    const failedDrop = async () => {
      const s = await started();
      type("a.ts", "1");
      await s.answer();
      await s.tick(500);
      editor.dropDraft(key("a.ts"));
      await s.answer(refused("drafts.write_failed", "a.ts"));
      expect(s.calls.splice(0)).toEqual(["keep a.ts=1", "drop a.ts"]);
      return s;
    };
    beforeEach(() => {
      const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
      return () => warn.mockRestore();
    });

    it("is sent again after the next change, until it goes through, and never reported", async () => {
      const s = await failedDrop();
      await s.tick(5000);
      expect(s.calls).toEqual([]); // not by itself
      type("b.ts", "1");
      await s.answer();
      expect(s.calls).toEqual(["keep b.ts=1", "drop a.ts"]);
      await s.answer(refused("drafts.write_failed", "a.ts"));
      await s.tick(500);
      editor.dropDraft(key("b.ts"));
      await s.answer();
      expect(s.calls.slice(2)).toEqual(["drop b.ts", "drop a.ts"]);
      await s.answer();
      type("b.ts", "2");
      await s.answer();
      expect(s.calls.slice(4)).toEqual(["keep b.ts=2"]);
      expect(s.waiting).toEqual([]);
      expect(s.reports).toEqual([]);
    });

    it("is sent again by flush, which resolves even when it fails again", async () => {
      const s = await failedDrop();
      let done = false;
      void s.store.flush().then(() => (done = true));
      expect(s.calls).toEqual(["drop a.ts"]);
      expect(done).toBe(false);
      await s.answer(refused("drafts.write_failed", "a.ts"));
      expect(done).toBe(true);
      void s.store.flush();
      expect(s.calls).toEqual(["drop a.ts", "drop a.ts"]);
      expect(s.reports).toEqual([]);
    });

    it("is not sent again once the file has new text, which it would take", async () => {
      const s = await failedDrop();
      type("a.ts", "2");
      await s.answer();
      type("b.ts", "1");
      await s.answer();
      void s.store.flush();
      await settle();
      expect(s.calls).toEqual(["keep a.ts=2", "keep b.ts=1"]);
    });

    it("nor when that text was typed before it failed", async () => {
      const s = await started();
      type("a.ts", "1");
      await s.answer();
      await s.tick(500);
      editor.dropDraft(key("a.ts"));
      type("a.ts", "2");
      await s.answer(refused("drafts.write_failed", "a.ts"));
      await s.answer();
      type("b.ts", "1");
      await s.answer();
      void s.store.flush();
      await settle();
      expect(s.calls).toEqual(["keep a.ts=1", "drop a.ts", "keep a.ts=2", "keep b.ts=1"]);
    });
  });

  it("keeps a moved file's text on disk all along: the old place goes once the new one is kept", async () => {
    const s = await started();
    type("a.ts", "1");
    await s.answer();
    editor.moveDraft(key("a.ts"), key("b.ts"), { root: ROOT, path: "b.ts" });
    expect(s.calls).toEqual(["keep a.ts=1", "keep b.ts=1"]);
    await s.answer();
    expect(s.calls.slice(2)).toEqual(["drop a.ts"]);
    await s.answer();
    // Back at once, while a.ts still pauses after its Keep.
    editor.moveDraft(key("b.ts"), key("a.ts"), { root: ROOT, path: "a.ts" });
    expect(s.calls).toHaveLength(3);
    await s.tick(500);
    await s.answer();
    expect(s.calls.slice(3)).toEqual(["keep a.ts=1", "drop b.ts"]);
  });

  describe("a move", () => {
    const move = (from: string, to: string) => editor.moveDraft(key(from), key(to), { root: ROOT, path: to });
    const flush = (s: ReturnType<typeof setup>) => (void s.store.flush(), settle());
    // a.ts is in the drafts file, and none is in its pause.
    const kept = async () => {
      const s = await started();
      type("a.ts", "1");
      await s.answer();
      await s.tick(500);
      s.calls.length = 0;
      return s;
    };
    // The same, moved to b.ts, which could not be kept.
    const refusedMove = async (code = "drafts.full", to = "b.ts") => {
      const s = await kept();
      move("a.ts", to);
      await s.answer(refused(code, to));
      await s.tick(500);
      return s;
    };

    it("leaves the old copy until the new place is kept, whatever is sent in between", async () => {
      const s = await refusedMove();
      await flush(s);
      type("c.ts", "1");
      await s.answer();
      type("b.ts", "2");
      await s.answer(refused("drafts.write_failed", "b.ts"));
      await flush(s);
      await s.tick(500);
      expect(s.calls).toEqual(["keep b.ts=1", "keep c.ts=1", "keep b.ts=2"]);
      type("b.ts", "3");
      await s.answer();
      await s.answer();
      expect(s.calls.slice(3)).toEqual(["keep b.ts=3", "drop a.ts"]);
      expect(s.waiting).toEqual([]);
      expect(s.reports).toHaveLength(1);
    });

    it("takes the old copy away when the new place may hold secrets", async () => {
      const s = await refusedMove("drafts.secret", ".env");
      expect(s.calls).toEqual(["keep .env=1", "drop a.ts"]);
    });

    it("on from there leaves the old copy if that is still in the file", async () => {
      const s = await refusedMove("drafts.secret", ".env");
      const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
      await s.answer(refused("drafts.write_failed", "a.ts"));
      warn.mockRestore();
      move(".env", "c.ts");
      await s.answer(refused("drafts.full", "c.ts"));
      await s.answer();
      await flush(s);
      expect(s.calls).toEqual(["keep .env=1", "drop a.ts", "keep c.ts=1", "drop .env"]);
    });

    it("takes the old copy away once the text is let go in the new place", async () => {
      const s = await refusedMove();
      editor.dropDraft(key("b.ts"));
      await s.answer();
      await s.answer();
      expect(s.calls).toEqual(["keep b.ts=1", "drop b.ts", "drop a.ts"]);
    });

    it("followed by another leaves the old copy until the last place is kept", async () => {
      const s = await refusedMove();
      move("b.ts", "c.ts");
      await s.answer(refused("drafts.full", "c.ts"));
      await s.tick(500);
      await s.answer(); // b.ts never had a copy: the Go side forgets it at once
      await flush(s);
      expect(s.calls).toEqual(["keep b.ts=1", "keep c.ts=1", "drop b.ts"]);
      type("c.ts", "2");
      await s.answer();
      await s.answer();
      expect(s.calls.slice(3)).toEqual(["keep c.ts=2", "drop a.ts"]);
    });

    it("followed by another before its Keep went, too", async () => {
      const s = await kept();
      type("x.ts", "1"); // in flight
      move("a.ts", "b.ts");
      move("b.ts", "c.ts");
      await s.answer();
      expect(s.calls).toEqual(["keep x.ts=1", "keep c.ts=1"]);
      await s.answer(refused("drafts.full", "c.ts"));
      await s.answer();
      await flush(s);
      expect(s.calls.slice(2)).toEqual(["drop b.ts"]);
    });

    it("of a restored draft leaves its old copy too", async () => {
      const s = await started(async () => ({ drafts: [saved("a.ts", "A")], movedTo: "" }));
      move("a.ts", "b.ts");
      await s.answer(refused("drafts.full", "b.ts"));
      await flush(s);
      expect(s.calls).toEqual(["keep b.ts=A"]);
    });

    it("and back leaves the text in its first place", async () => {
      const s = await refusedMove();
      move("b.ts", "a.ts");
      await s.answer();
      await s.answer();
      await flush(s);
      expect(s.calls).toEqual(["keep b.ts=1", "keep a.ts=1", "drop b.ts"]);
    });

    it("and back before its Keep went, too", async () => {
      const s = await kept();
      type("x.ts", "1"); // in flight
      move("a.ts", "b.ts");
      move("b.ts", "a.ts");
      await s.answer();
      await s.answer();
      await s.answer();
      await flush(s);
      expect(s.calls).toEqual(["keep x.ts=1", "keep a.ts=1", "drop b.ts"]);
    });

    it("does not take what is typed in a new file of the old name", async () => {
      const s = await refusedMove();
      type("a.ts", "new");
      await s.answer();
      type("b.ts", "2");
      await s.answer();
      await flush(s);
      expect(s.calls).toEqual(["keep b.ts=1", "keep a.ts=new", "keep b.ts=2"]);
    });

    it("leaves the old copy too when a new file of the old name could not be kept and is let go", async () => {
      const s = await refusedMove();
      type("a.ts", "new");
      await s.answer(refused("drafts.full", "a.ts"));
      editor.dropDraft(key("a.ts"));
      await flush(s);
      expect(s.calls).toEqual(["keep b.ts=1", "keep a.ts=new"]);
      await s.tick(500);
      type("b.ts", "2");
      await s.answer();
      await s.answer();
      expect(s.calls.slice(2)).toEqual(["keep b.ts=2", "drop a.ts"]);
    });

    it("made while the text is being kept in its old place leaves that copy", async () => {
      const s = await kept();
      type("a.ts", "2"); // in flight
      move("a.ts", "b.ts");
      await s.answer();
      await s.answer(refused("drafts.full", "b.ts"));
      await flush(s);
      expect(s.calls).toEqual(["keep a.ts=2", "keep b.ts=2"]);
    });

    it("followed by another while the text is being kept in its first place leaves that copy", async () => {
      const s = await started();
      type("a.ts", "1"); // in flight
      move("a.ts", "b.ts");
      move("b.ts", "c.ts");
      await s.answer();
      expect(s.calls).toEqual(["keep a.ts=1", "keep c.ts=1"]);
      await s.answer(refused("drafts.full", "c.ts"));
      await s.answer();
      await flush(s);
      expect(s.calls.slice(2)).toEqual(["drop b.ts"]);
    });

    it("that swaps two files leaves each text in its place", async () => {
      const s = await kept();
      type("b.ts", "2");
      await s.answer();
      await s.tick(500);
      type("x.ts", "1"); // in flight
      move("a.ts", "tmp.ts");
      move("b.ts", "a.ts");
      move("tmp.ts", "b.ts");
      const file = new Map([["a.ts", "1"], ["b.ts", "2"]]);
      for (let i = 2; i < s.calls.length || s.waiting.length; i++) await s.answer();
      for (const c of s.calls) {
        const [, op, path, text] = /^(keep|drop) ([^=]+)=?(.*)$/.exec(c)!;
        if (op === "keep") file.set(path, text);
        else file.delete(path);
      }
      expect(Object.fromEntries(file)).toEqual({ "a.ts": "2", "b.ts": "1", "x.ts": "1" });
    });
  });

  it("does not let a drop that waits take the text typed after it", async () => {
    const s = await started();
    type("b.ts", "1");
    await s.answer();
    await s.tick(500);
    type("a.ts", "1");
    await s.answer();
    type("a.ts", "2"); // in its pause
    editor.dropDraft(key("b.ts")); // waits behind it
    type("b.ts", "new"); // in no pause
    expect(s.calls).toEqual(["keep b.ts=1", "keep a.ts=1"]);
    await s.tick(500);
    await s.answer();
    await s.answer();
    await s.answer();
    expect(s.calls.slice(2)).toEqual(["keep a.ts=2", "drop b.ts", "keep b.ts=new"]);
  });
});

describe("a Keep that fails", () => {
  it("is reported once per file, and again only after a success", async () => {
    const s = await started();
    const keep = async (path: string, text: string, err?: unknown) => {
      type(path, text);
      await s.answer(err);
      await s.tick(500);
    };
    await keep("a.ts", "1", refused("drafts.write_failed", "a.ts"));
    expect(s.reports).toEqual([
      {
        kind: "warning",
        text: "orch could not write a safety copy of the unsaved changes to a.ts. Save it before you quit",
        detail: "refused a.ts",
        code: "drafts.write_failed",
        params: { path: "a.ts" },
      },
    ]);
    expect(s.calls).toHaveLength(1); // not tried again by itself
    await keep("a.ts", "2", refused("drafts.write_failed", "a.ts")); // tried again at the next change
    expect(s.calls).toHaveLength(2);
    expect(s.reports).toHaveLength(1);
    await keep("b.ts", "1", refused("drafts.too_large", "b.ts"));
    expect(s.reports).toHaveLength(2);
    await keep("a.ts", "3");
    await keep("a.ts", "4", refused("drafts.write_failed", "a.ts"));
    expect(s.reports).toHaveLength(3);
  });
});

describe("restore", () => {
  it("sends nothing before List answers", async () => {
    let done = (_: DraftList) => {};
    const s = setup(() => new Promise((resolve) => (done = resolve)));
    type("a.ts", "1");
    const tabs = s.store.restore();
    type("a.ts", "2");
    await s.tick(5000);
    expect(s.calls).toEqual([]);
    done({ drafts: [], movedTo: "" });
    await tabs;
    await settle();
    expect(s.calls).toEqual(["keep a.ts=2"]);
  });

  it("lets the sends start when List fails, and says until dismissed that the saved text is not back, and why", async () => {
    const s = setup(() => Promise.reject(new Error("reading the drafts file: denied")));
    type("a.ts", "1");
    expect(await s.store.restore()).toEqual([{ kind: "file", root: ROOT, path: "a.ts" }]);
    await settle();
    expect(s.calls).toEqual(["keep a.ts=1"]);
    expect(s.reports).toEqual([
      {
        kind: "error",
        text: "orch could not read its copy of your unsaved files, so what you had not saved last time was not brought back. The file was left as it is: reading the drafts file: denied",
        detail: "reading the drafts file: denied",
      },
    ]);
  });

  it("puts every saved draft back and answers their tabs, the last saved last", async () => {
    const far = "remote://ab12cd34/srv/app";
    const s = setup(async () => ({ drafts: [saved("a.ts", "A"), saved("b:c.ts", "B", far)], movedTo: "" }));
    expect(await s.store.restore()).toEqual([
      { kind: "file", root: ROOT, path: "a.ts" },
      { kind: "file", root: far, path: "b:c.ts" },
    ]);
    expect(editor.draftOf(key("a.ts"))).toEqual({ root: ROOT, path: "a.ts", text: "A", base: "v0" });
    expect(editor.dirtyKeys().has(key("b:c.ts", far))).toBe(true);
    await s.tick(5000);
    expect(s.calls).toEqual([]); // the file has them already
    expect(s.reports).toEqual([]);
  });

  it("does not replace a draft typed before the answer", async () => {
    const s = setup(async () => ({ drafts: [saved("a.ts", "old")], movedTo: "" }));
    type("a.ts", "new");
    expect(await s.store.restore()).toHaveLength(1);
    expect(editor.draftOf(key("a.ts"))?.text).toBe("new");
    await settle();
    expect(s.calls).toEqual(["keep a.ts=new"]);
  });

  it("brings the saved text back when what was typed before the answer was dropped", async () => {
    const s = setup(async () => ({ drafts: [saved("a.ts", "old")], movedTo: "" }));
    type("a.ts", "x");
    editor.dropDraft(key("a.ts")); // undone: it says nothing of the text in the file
    type("b.ts", "x");
    editor.dropDraft(key("b.ts"));
    await s.store.restore();
    await settle();
    expect(editor.draftOf(key("a.ts"))?.text).toBe("old");
    expect(s.calls).toEqual(["drop b.ts"]);
  });

  it("asks List once, and answers the drafts of the moment when called again", async () => {
    const s = await started(async () => ({ drafts: [saved("a.ts", "A"), saved("b.ts", "B")], movedTo: "" }));
    editor.dropDraft(key("a.ts"));
    type("c.ts", "C");
    expect(await s.store.restore()).toEqual([
      { kind: "file", root: ROOT, path: "b.ts" },
      { kind: "file", root: ROOT, path: "c.ts" },
    ]);
    expect(s.List).toHaveBeenCalledTimes(1);
  });

  it("asks List once when called twice before the answer", async () => {
    const s = setup(async () => ({ drafts: [saved("a.ts", "A")], movedTo: "" }));
    const both = await Promise.all([s.store.restore(), s.store.restore()]);
    expect(both.map((t) => t.length)).toEqual([1, 1]);
    expect(s.List).toHaveBeenCalledTimes(1);
  });

  it("says where a drafts file that did not load is", async () => {
    const s = await started(async () => ({ drafts: null, movedTo: "/cfg/drafts.json.broken-20261225T100000Z" }));
    expect(s.reports).toEqual([
      { kind: "error", text: "orch could not read its copy of your unsaved files. It was not deleted: it is at /cfg/drafts.json.broken-20261225T100000Z. If you repair it, put it back with orch closed" },
    ]);
  });
});

describe("flush", () => {
  const resolved = (p: Promise<void>) => {
    const state = { done: false };
    void p.then(() => (state.done = true));
    return state;
  };

  it("sends the waiting text without its pause and resolves once Keep has rejected", async () => {
    const s = await started();
    type("a.ts", "1");
    type("a.ts", "2");
    const f = resolved(s.store.flush());
    await s.answer();
    expect(s.calls).toEqual(["keep a.ts=1", "keep a.ts=2"]);
    expect(f.done).toBe(false);
    await s.answer(refused("drafts.write_failed", "a.ts"));
    expect(f.done).toBe(true);
  });

  it("sends the waiting drops too, and resolves at once with nothing to send", async () => {
    const s = await started();
    await s.store.flush();
    type("a.ts", "1");
    editor.dropDraft(key("a.ts"));
    const f = resolved(s.store.flush());
    await s.answer();
    expect(f.done).toBe(false);
    await s.answer();
    expect(s.calls).toEqual(["keep a.ts=1", "drop a.ts"]);
    expect(f.done).toBe(true);
  });

  it("does not wait for what is typed after it, whose pause starts again", async () => {
    const s = await started();
    type("a.ts", "1");
    await s.answer();
    type("a.ts", "2");
    await s.tick(300);
    const f = resolved(s.store.flush());
    type("a.ts", "3");
    await s.answer();
    expect(f.done).toBe(true);
    expect(s.calls).toEqual(["keep a.ts=1", "keep a.ts=2"]);
    await s.tick(499);
    expect(s.calls).toHaveLength(2);
    await s.tick(1);
    expect(s.calls[2]).toBe("keep a.ts=3");
  });
});

describe("kept", () => {
  it("says how the last Keep of a file went, and tells who listens", async () => {
    const h = setup();
    await h.store.restore();
    const heard = vi.fn();
    h.store.subscribe(heard);
    expect(h.store.kept(ROOT, "a")).toBeUndefined();
    type("a", "one");
    await h.answer();
    expect(h.store.kept(ROOT, "a")).toBe(true);
    type("a", "two");
    await h.tick(500);
    await h.answer(refused("drafts.write_failed", "a"));
    expect(h.store.kept(ROOT, "a")).toBe(false);
    expect(heard).toHaveBeenCalledTimes(2);
    editor.dropDraft(key("a"));
    expect(h.store.kept(ROOT, "a")).toBeUndefined();
  });
});
