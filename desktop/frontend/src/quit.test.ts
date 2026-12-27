import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Drafts: {}, Quit: {} }));

import { dropDraft, seedDraft } from "./editor";
import type { QuitAsk, UnsavedFile } from "./models";
import { createQuitStore } from "./quit";
import { tabKey } from "./tabs";

// The question before quitting, without its dialog: what is answered and when.

const ask = (round: number): QuitAsk => ({ round, files: [], chats: [{ agent: "claude", folder: "/w/a" }] });

function setup() {
  const timers: { ms: number; fn: () => void }[] = [];
  let flushed: () => void = () => {};
  const flush = vi.fn(() => new Promise<void>((done) => (flushed = done)));
  const api = { Ack: vi.fn(async (_: number) => {}), Answer: vi.fn(async (_: number, __: boolean, ___: boolean) => {}) };
  const fail = vi.fn();
  const scheduler = {
    after: (ms: number, fn: () => void) => {
      timers.push({ ms, fn });
      return () => {};
    },
  };
  const outcomes: Record<string, boolean> = {};
  const drafts = { flush, kept: (_: string, path: string) => outcomes[path], subscribe: () => () => {} };
  const store = createQuitStore({ api, drafts, scheduler, fail });
  return { store, api, flush, fail, timers, outcomes, resolveFlush: () => flushed() };
}

const settle = () => new Promise((r) => setTimeout(r, 0));

describe("the answer", () => {
  it("yes is answered only after the drafts were flushed", async () => {
    const h = setup();
    h.store.onQuitAsked(ask(1));
    h.store.answer(true);
    await settle();
    expect(h.flush).toHaveBeenCalledTimes(1);
    expect(h.api.Answer).not.toHaveBeenCalled();
    h.resolveFlush();
    await settle();
    expect(h.api.Answer.mock.calls).toEqual([[1, true, false]]);
  });

  it("yes is answered after 2 seconds when the flush never resolves", async () => {
    const h = setup();
    h.store.onQuitAsked(ask(1));
    h.store.answer(true);
    await settle();
    expect(h.api.Answer).not.toHaveBeenCalled();
    expect(h.timers.map((t) => t.ms)).toEqual([2000]);
    h.timers[0].fn();
    await settle();
    expect(h.api.Answer.mock.calls).toEqual([[1, true, false]]);
  });

  it("no is answered at once, without a flush", () => {
    const h = setup();
    h.store.onQuitAsked(ask(1));
    h.store.answer(false);
    expect(h.api.Answer.mock.calls).toEqual([[1, false, false]]);
    expect(h.flush).not.toHaveBeenCalled();
  });

  it("closes the question after either answer", () => {
    const h = setup();
    h.store.onQuitAsked(ask(1));
    h.store.answer(false);
    expect(h.store.snapshot()).toBeNull();
    h.store.onQuitAsked(ask(2));
    h.store.answer(true);
    expect(h.store.snapshot()).toBeNull();
  });

  it("is given once", () => {
    const h = setup();
    h.store.onQuitAsked(ask(1));
    h.store.answer(false);
    h.store.answer(true);
    expect(h.api.Answer).toHaveBeenCalledTimes(1);
  });

  it("that the Go side rejects is reported", async () => {
    const h = setup();
    const err = new Error("gone");
    h.api.Answer.mockRejectedValueOnce(err);
    h.store.onQuitAsked(ask(1));
    h.store.answer(false);
    await settle();
    expect(h.fail).toHaveBeenCalledWith(err);
  });
});

describe("rounds", () => {
  it("a newer one replaces the question and an older one is ignored", () => {
    const h = setup();
    const heard = vi.fn();
    h.store.subscribe(heard);
    h.store.onQuitAsked(ask(2));
    h.store.onQuitAsked(ask(3));
    expect(h.store.snapshot()?.round).toBe(3);
    h.store.onQuitAsked(ask(1));
    expect(h.store.snapshot()?.round).toBe(3);
    expect(heard).toHaveBeenCalledTimes(2);
    h.store.answer(false);
    h.store.onQuitAsked(ask(3));
    expect(h.store.snapshot()).toBeNull();
  });
});

describe("a yes and a round that came after it", () => {
  it("is not the answer to the newer round, which is shown instead", async () => {
    const h = setup();
    h.store.onQuitAsked(ask(1));
    h.store.answer(true);
    h.store.onQuitAsked(ask(2));
    expect(h.store.snapshot()?.round).toBe(2);
    h.resolveFlush();
    await settle();
    expect(h.api.Answer).not.toHaveBeenCalled();
    h.store.answer(true);
    h.resolveFlush();
    await settle();
    expect(h.api.Answer.mock.calls).toEqual([[2, true, false]]);
  });
});

describe("a copy that fails after the yes", () => {
  const key = tabKey({ kind: "file", root: "/w/a", path: "big.go" });
  const files: UnsavedFile[] = [{ root: "/w/a", path: "big.go", kept: true }];
  beforeEach(() => seedDraft(key, { root: "/w/a", path: "big.go", text: "x", base: "v1" }));
  afterEach(() => dropDraft(key));

  const yes = async (h: ReturnType<typeof setup>, fails: boolean) => {
    h.store.answer(true);
    if (fails) h.outcomes["big.go"] = false;
    h.resolveFlush();
    await settle();
  };

  it("shows the same round again instead of answering, and the second yes quits", async () => {
    const h = setup();
    h.store.onQuitAsked({ round: 1, files, chats: [] });
    await yes(h, true);
    expect(h.api.Answer).not.toHaveBeenCalled();
    expect(h.store.snapshot()?.round).toBe(1);
    expect(h.store.isKept(files[0])).toBe(false);
    await yes(h, true);
    expect(h.api.Answer.mock.calls).toEqual([[1, true, false]]);
  });

  it("asks once more per round only, however the copies go", async () => {
    const h = setup();
    h.store.onQuitAsked({ round: 1, files, chats: [] });
    await yes(h, true);
    delete h.outcomes["big.go"]; // shown as kept again
    await yes(h, true);
    expect(h.api.Answer.mock.calls).toEqual([[1, true, false]]);
  });

  it("does not ask again about a file that was already under the warning", async () => {
    const h = setup();
    h.outcomes["big.go"] = false;
    h.store.onQuitAsked({ round: 1, files, chats: [] });
    await yes(h, true);
    expect(h.api.Answer.mock.calls).toEqual([[1, true, false]]);
  });

  it("asks about the newest round when one arrived while the yes waited", async () => {
    const h = setup();
    h.store.onQuitAsked({ round: 1, files, chats: [] });
    h.store.answer(true);
    h.store.onQuitAsked({ round: 2, files, chats: [] });
    h.outcomes["big.go"] = false;
    h.resolveFlush();
    await settle();
    expect(h.api.Answer).not.toHaveBeenCalled();
    expect(h.store.snapshot()?.round).toBe(2);
  });
});
