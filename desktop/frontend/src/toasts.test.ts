import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import { codedToast, createToastStore, detailText, errorToast, FOLD_AFTER, hasDetail, LIFETIME, type Scheduler, type ToastInput } from "./toasts";

afterEach(() => setLanguage("en"));

// A clock the test moves by hand: after() queues, tick(ms) runs what is due.
function fakeScheduler() {
  let now = 0;
  let queued: { at: number; fn: () => void; live: boolean }[] = [];
  const scheduler: Scheduler = {
    after(ms, fn) {
      const job = { at: now + ms, fn, live: true };
      queued.push(job);
      return () => void (job.live = false);
    },
  };
  const tick = (ms: number) => {
    now += ms;
    const due = queued.filter((j) => j.live && j.at <= now);
    queued = queued.filter((j) => !due.includes(j));
    due.forEach((j) => j.fn());
  };
  const pending = () => queued.filter((j) => j.live).length;
  return { scheduler, tick, pending };
}

const texts = (s: ReturnType<typeof createToastStore>) => s.snapshot().visible.map((t) => t.text);
const folded = (s: ReturnType<typeof createToastStore>) => s.snapshot().folded.map((t) => t.text);
const error = (text: string): ToastInput => ({ kind: "error", text });
const info = (text: string): ToastInput => ({ kind: "info", text });

describe("the toast store", () => {
  it("shows what is pushed, oldest first, and dismisses by id", () => {
    const s = createToastStore({ scheduler: fakeScheduler().scheduler });
    const a = s.push(error("a"));
    s.push(info("b"));
    expect(texts(s)).toEqual(["a", "b"]);
    s.dismiss(a);
    expect(texts(s)).toEqual(["b"]);
    s.dismiss(a); // already gone: nothing happens
    expect(texts(s)).toEqual(["b"]);
  });

  it("bumps the count of an identical toast pushed again instead of stacking a copy", () => {
    const s = createToastStore({ scheduler: fakeScheduler().scheduler });
    const first = s.push(error("disk full"));
    expect(s.push(error("disk full"))).toBe(first);
    expect(s.push(error("disk full"))).toBe(first);
    expect(s.snapshot().visible).toMatchObject([{ text: "disk full", count: 3 }]);
  });

  it("stacks the same text again once something else came between, or the kind or detail differs", () => {
    const s = createToastStore({ scheduler: fakeScheduler().scheduler });
    s.push(error("x"));
    s.push(error("y"));
    s.push(error("x"));
    s.push({ kind: "warning", text: "x" });
    expect(texts(s)).toEqual(["x", "y", "x", "x"]);
    s.clear();
    s.push({ kind: "error", text: "x", detail: "one" });
    s.push({ kind: "error", text: "x", detail: "two" });
    expect(s.snapshot().visible).toHaveLength(2);
  });

  it("dedupes again after the identical toast was dismissed only by pushing a fresh one", () => {
    const s = createToastStore({ scheduler: fakeScheduler().scheduler });
    const id = s.push(error("x"));
    s.dismiss(id);
    const again = s.push(error("x"));
    expect(again).not.toBe(id);
    expect(s.snapshot().visible).toMatchObject([{ count: 1 }]);
  });

  it("keeps errors until they are dismissed: they float, then fold into the list", () => {
    const clock = fakeScheduler();
    const s = createToastStore({ scheduler: clock.scheduler });
    s.push(error("sticky"));
    clock.tick(FOLD_AFTER - 1);
    expect(texts(s)).toEqual(["sticky"]);
    expect(folded(s)).toEqual([]);
    clock.tick(1);
    expect(texts(s)).toEqual([]);
    expect(folded(s)).toEqual(["sticky"]);
    clock.tick(60 * 60 * 1000);
    expect(folded(s)).toEqual(["sticky"]);
  });

  it("lets info and success go by themselves, and warnings later", () => {
    const clock = fakeScheduler();
    const s = createToastStore({ scheduler: clock.scheduler });
    s.push(info("saved"));
    s.push({ kind: "success", text: "pushed" });
    s.push({ kind: "warning", text: "careful" });
    clock.tick(LIFETIME.info! - 1);
    expect(texts(s)).toEqual(["saved", "pushed", "careful"]);
    clock.tick(1);
    expect(texts(s)).toEqual(["careful"]);
    clock.tick(LIFETIME.warning! - LIFETIME.info!);
    expect(texts(s)).toEqual([]);
  });

  it("starts an auto-dismissed toast's time again when it is pushed again", () => {
    const clock = fakeScheduler();
    const s = createToastStore({ scheduler: clock.scheduler });
    s.push(info("saved"));
    clock.tick(4000);
    s.push(info("saved"));
    clock.tick(4000);
    expect(s.snapshot().visible).toMatchObject([{ text: "saved", count: 2 }]);
    clock.tick(1000);
    expect(texts(s)).toEqual([]);
  });

  it("cancels the timer of a toast dismissed by hand", () => {
    const clock = fakeScheduler();
    const s = createToastStore({ scheduler: clock.scheduler });
    const id = s.push(info("x"));
    expect(clock.pending()).toBe(1);
    s.dismiss(id);
    expect(clock.pending()).toBe(0);
  });

  it("caps what shows: a new toast pushes out the oldest one that is not an error", () => {
    const s = createToastStore({ scheduler: fakeScheduler().scheduler, max: 3 });
    s.push(error("e1"));
    s.push(info("i1"));
    s.push(info("i2"));
    s.push(error("e2"));
    expect(texts(s)).toEqual(["e1", "i2", "e2"]);
    expect(s.snapshot().waiting).toBe(0);
  });

  it("keeps the oldest error when every toast up is an error: the new one waits, and shows once one is dismissed", () => {
    const clock = fakeScheduler();
    const s = createToastStore({ scheduler: clock.scheduler, max: 2, foldAfter: null });
    const e1 = s.push(error("e1"));
    s.push(error("e2"));
    s.push(info("late"));
    expect(texts(s)).toEqual(["e1", "e2"]);
    expect(s.snapshot().waiting).toBe(1);
    // A waiting toast's clock has not started.
    clock.tick(LIFETIME.info! * 2);
    expect(s.snapshot().waiting).toBe(1);
    s.dismiss(e1);
    expect(texts(s)).toEqual(["e2", "late"]);
    expect(s.snapshot().waiting).toBe(0);
    clock.tick(LIFETIME.info!);
    expect(texts(s)).toEqual(["e2"]);
  });

  it("notifies subscribers and hands out the same snapshot until something changes", () => {
    const s = createToastStore({ scheduler: fakeScheduler().scheduler });
    let calls = 0;
    const off = s.subscribe(() => calls++);
    const before = s.snapshot();
    expect(s.snapshot()).toBe(before);
    s.push(error("x"));
    expect(calls).toBe(1);
    expect(s.snapshot()).not.toBe(before);
    off();
    s.clear();
    expect(calls).toBe(1);
    expect(texts(s)).toEqual([]);
  });
});

describe("folding", () => {
  const make = (max?: number) => {
    const clock = fakeScheduler();
    return { clock, s: createToastStore({ scheduler: clock.scheduler, max }) };
  };

  it("stops the clock while the card is held and starts it again on release", () => {
    const { clock, s } = make();
    const id = s.push(error("e"));
    clock.tick(FOLD_AFTER - 1);
    s.hold(id, true);
    s.push(info("other")); // a change in the list must not restart a held clock
    clock.tick(FOLD_AFTER * 3);
    expect(texts(s)).toContain("e");
    s.hold(id, false);
    clock.tick(FOLD_AFTER - 1);
    expect(texts(s)).toEqual(["e"]);
    clock.tick(1);
    expect(folded(s)).toEqual(["e"]);
  });

  it("leaves passing notices to go by themselves", () => {
    const { clock, s } = make();
    s.push(info("saved"));
    s.push({ kind: "warning", text: "careful" });
    clock.tick(FOLD_AFTER);
    expect(texts(s)).toEqual([]);
    expect(folded(s)).toEqual([]);
  });

  it("floats a new error again, a repeated one too, and loses none", () => {
    const { clock, s } = make(2);
    s.push(error("a"));
    s.push(error("b"));
    s.push(error("c")); // waits
    clock.tick(FOLD_AFTER);
    expect(folded(s)).toEqual(["a", "b"]);
    expect(texts(s)).toEqual(["c"]); // folded ones take no floating place
    expect(s.snapshot().waiting).toBe(0);
    clock.tick(FOLD_AFTER);
    expect(folded(s)).toEqual(["a", "b", "c"]);
    s.push(error("c"));
    expect(texts(s)).toEqual(["c"]);
    expect(folded(s)).toEqual(["a", "b"]);
    expect(s.snapshot().visible[0].count).toBe(2);
  });

  it("opening the list folds the floating errors into it; close and close all take them away", () => {
    const { s } = make();
    const a = s.push(error("a"));
    s.push(error("b"));
    s.push(info("i"));
    s.setOpen(true);
    expect(folded(s)).toEqual(["a", "b"]);
    expect(texts(s)).toEqual(["i"]);
    expect(s.snapshot().open).toBe(true);
    s.dismiss(a);
    expect(folded(s)).toEqual(["b"]);
    s.dismissFolded();
    expect(folded(s)).toEqual([]);
    expect(texts(s)).toEqual(["i"]);
    expect(s.snapshot().open).toBe(false); // nothing left to list
  });
});

// What a bound method's *Coded error looks like once Wails has thrown it.
const thrown = (message: string, cause?: unknown) => Object.assign(new Error(message), { cause });

describe("errorToast", () => {
  it("shows the translated text and keeps the English message, code and params as detail", () => {
    setLanguage("es");
    const err = thrown("port 5173 is not listening in this project", { code: "share.not_listening", params: { port: "5173" } });
    expect(errorToast(err)).toEqual({
      kind: "error",
      text: "el puerto 5173 no está escuchando en este proyecto: inicia su servidor y vuelve a compartir",
      detail: "port 5173 is not listening in this project",
      code: "share.not_listening",
      params: { port: "5173" },
    });
  });

  it("leads with a context, or builds the text from the reason", () => {
    const err = new Error("boom");
    expect(errorToast(err, "Saving failed").text).toBe("Saving failed: boom");
    expect(errorToast(err, (reason) => `could not send (${reason})`).text).toBe("could not send (boom)");
  });

  it("takes anything thrown, not only an Error", () => {
    expect(errorToast("plain")).toMatchObject({ kind: "error", text: "plain", detail: "plain", code: undefined });
  });
});

describe("codedToast", () => {
  it("translates a struct's code and keeps the Go text as detail", () => {
    setLanguage("es");
    const t = codedToast("error", "share.not_listening", { port: "80" }, "port 80 is not listening in this project");
    expect(t).toMatchObject({ kind: "error", text: "el puerto 80 no está escuchando en este proyecto: inicia su servidor y vuelve a compartir", code: "share.not_listening", detail: "port 80 is not listening in this project" });
  });
});

describe("details", () => {
  it("are code, message and params, one per line", () => {
    expect(detailText({ code: "a.b", detail: "it broke", params: { z: "1", a: "2", none: undefined } })).toBe('code: a.b\nmessage: it broke\nparams: {"a":"2","z":"1"}');
    expect(detailText({})).toBe("");
  });

  it("exist only when they say more than the text", () => {
    expect(hasDetail({ kind: "error", text: "boom", detail: "boom" })).toBe(false);
    expect(hasDetail({ kind: "error", text: "estalló", detail: "boom" })).toBe(true);
    expect(hasDetail({ kind: "error", text: "boom", code: "x.y" })).toBe(true);
    expect(hasDetail({ kind: "info", text: "saved" })).toBe(false);
  });
});
