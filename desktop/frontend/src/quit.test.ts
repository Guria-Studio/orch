import { describe, expect, it, vi } from "vitest";

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Drafts: {}, Quit: {} }));

import type { QuitAsk } from "./models";
import { createQuitStore } from "./quit";

// The question before quitting, without its dialog: what is answered and when.

const ask = (round: number): QuitAsk => ({ round, files: [], chats: [{ agent: "claude", folder: "/w/a" }] });

function setup() {
  const timers: { ms: number; fn: () => void }[] = [];
  let flushed: () => void = () => {};
  const flush = vi.fn(() => new Promise<void>((done) => (flushed = done)));
  const api = { Ack: vi.fn(async (_: number) => {}), Answer: vi.fn(async (_: number, __: boolean) => {}) };
  const fail = vi.fn();
  const scheduler = {
    after: (ms: number, fn: () => void) => {
      timers.push({ ms, fn });
      return () => {};
    },
  };
  const store = createQuitStore({ api, flush, scheduler, fail });
  return { store, api, flush, fail, timers, resolveFlush: () => flushed() };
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
    expect(h.api.Answer.mock.calls).toEqual([[1, true]]);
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
    expect(h.api.Answer.mock.calls).toEqual([[1, true]]);
  });

  it("no is answered at once, without a flush", () => {
    const h = setup();
    h.store.onQuitAsked(ask(1));
    h.store.answer(false);
    expect(h.api.Answer.mock.calls).toEqual([[1, false]]);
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

  it("one that arrives while a yes waits for the drafts gets that yes, unasked", async () => {
    const h = setup();
    h.store.onQuitAsked(ask(1));
    h.store.answer(true);
    h.store.onQuitAsked(ask(2));
    expect(h.store.snapshot()).toBeNull();
    h.resolveFlush();
    await settle();
    expect(h.api.Answer.mock.calls).toEqual([[2, true]]);
  });
});
