import { describe, expect, it } from "vitest";
import { back, canBack, canForward, current, forward, historyOf, navigate, MAX_HISTORY, reload, start } from "./browserHistory";

describe("browser history", () => {
  it("starts empty, or on the tab's address", () => {
    expect(current(start(""))).toBe("");
    expect(current(start("http://a/"))).toBe("http://a/");
    expect(canBack(start("http://a/"))).toBe(false);
  });
  it("navigates, goes back and forward", () => {
    let h = navigate(navigate(start("http://a/"), "http://b/"), "http://c/");
    expect(h.stack).toEqual(["http://a/", "http://b/", "http://c/"]);
    expect(current(h)).toBe("http://c/");
    h = back(back(h));
    expect(current(h)).toBe("http://a/");
    expect(canBack(h)).toBe(false);
    expect(canForward(h)).toBe(true);
    expect(current(back(h))).toBe("http://a/"); // at the start it stays
    h = forward(h);
    expect(current(h)).toBe("http://b/");
    h = forward(forward(h));
    expect(current(h)).toBe("http://c/");
    expect(canForward(h)).toBe(false);
  });
  it("drops the forward entries when navigating after going back", () => {
    let h = navigate(navigate(start("http://a/"), "http://b/"), "http://c/");
    h = navigate(back(h), "http://d/");
    expect(h.stack).toEqual(["http://a/", "http://b/", "http://d/"]);
    expect(canForward(h)).toBe(false);
  });
  it("does not add the same address twice in a row, and a reload is not an entry", () => {
    let h = navigate(start("http://a/"), "http://a/");
    expect(h.stack).toEqual(["http://a/"]);
    h = navigate(h, "http://b/");
    expect(navigate(h, "http://b/")).toBe(h);
    expect(reload(h)).toEqual(h);
    h = back(h);
    expect(navigate(h, "http://a/")).toBe(h); // same as the current one, forward kept
    expect(canForward(navigate(h, "http://a/"))).toBe(true);
  });
  it("allows the same address again after another", () => {
    const h = navigate(navigate(start("http://a/"), "http://b/"), "http://a/");
    expect(h.stack).toEqual(["http://a/", "http://b/", "http://a/"]);
  });
  it("navigating from the blank start page starts a stack", () => {
    const h = navigate(start(""), "http://a/");
    expect(h.stack).toEqual(["http://a/"]);
    expect(h.index).toBe(0);
  });
  it("keeps the newest entries when it grows past its cap", () => {
    let h = start("http://0/");
    for (let i = 1; i < MAX_HISTORY + 20; i++) h = navigate(h, `http://${i}/`);
    expect(h.stack).toHaveLength(MAX_HISTORY);
    expect(current(h)).toBe(`http://${MAX_HISTORY + 19}/`);
    expect(h.index).toBe(MAX_HISTORY - 1);
  });
  it("derives the history of a tab that has none, or a broken one, from its url", () => {
    expect(historyOf({ url: "http://a/" })).toEqual({ stack: ["http://a/"], index: 0 });
    expect(historyOf({ url: "" })).toEqual({ stack: [], index: -1 });
    const good = { stack: ["http://a/", "http://b/"], index: 1 };
    expect(historyOf({ url: "http://b/", history: good })).toBe(good);
    expect(historyOf({ url: "http://x/", history: good })).toEqual({ stack: ["http://x/"], index: 0 }); // disagrees with the url
    expect(historyOf({ url: "http://a/", history: { stack: ["http://a/"], index: 5 } })).toEqual({ stack: ["http://a/"], index: 0 });
    expect(historyOf({ url: "http://a/", history: { stack: "no", index: 0 } as never })).toEqual({ stack: ["http://a/"], index: 0 });
  });
});
