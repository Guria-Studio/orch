import { afterEach, describe, expect, it } from "vitest";
import { clampReveal, onReveal, peekReveal, previewScrollTop, requestReveal, takeReveal } from "./reveal";

const A = "file:/r/a.ts";
const B = "file:/r/b.ts";

afterEach(() => {
  takeReveal(A);
  takeReveal(B);
});

describe("one-shot reveal store", () => {
  it("is seen by peekReveal any number of times and by takeReveal once", () => {
    requestReveal(A, { line: 7, column: 3 });
    expect(peekReveal(A)).toEqual({ line: 7, column: 3 });
    expect(peekReveal(A)).toEqual({ line: 7, column: 3 });
    expect(takeReveal(A)).toEqual({ line: 7, column: 3 });
    expect(takeReveal(A)).toBeUndefined();
    expect(peekReveal(A)).toBeUndefined();
  });

  it("gives a subscriber a reveal requested after it subscribed, and consumes it", () => {
    const seen: number[] = [];
    const off = onReveal(A, (r) => seen.push(r.line));
    requestReveal(A, { line: 4 });
    expect(seen).toEqual([4]);
    expect(peekReveal(A)).toBeUndefined();
    off();
  });

  it("gives a subscriber nothing after it unsubscribed, and keeps the reveal for the next taker", () => {
    const seen: number[] = [];
    const off = onReveal(A, (r) => seen.push(r.line));
    off();
    requestReveal(A, { line: 9 });
    expect(seen).toEqual([]);
    expect(takeReveal(A)).toEqual({ line: 9 });
  });

  it("does not mix the reveals of two keys", () => {
    const seenB: number[] = [];
    const off = onReveal(B, (r) => seenB.push(r.line));
    requestReveal(A, { line: 1 });
    requestReveal(B, { line: 2 });
    expect(seenB).toEqual([2]);
    expect(peekReveal(A)).toEqual({ line: 1 });
    expect(takeReveal(B)).toBeUndefined();
    off();
  });
});

describe("clampReveal", () => {
  // 100 lines, each 10 characters long, except line 100 with 4.
  const len = (l: number) => (l === 100 ? 4 : 10);

  it("sends a line past the end to the last line", () => {
    expect(clampReveal({ line: 500, column: 1 }, 100, len)).toEqual({ line: 100, column: 1, length: undefined });
  });

  it("sends a column past the end of the line to the line's end", () => {
    expect(clampReveal({ line: 3, column: 99 }, 100, len).column).toBe(11);
    expect(clampReveal({ line: 500, column: 99 }, 100, len)).toMatchObject({ line: 100, column: 5 });
  });

  it("leaves a position inside the file as it is and never goes below the first line or column", () => {
    expect(clampReveal({ line: 5, column: 4, length: 3 }, 100, len)).toEqual({ line: 5, column: 4, length: 3 });
    expect(clampReveal({ line: 0, column: 0 }, 100, len)).toMatchObject({ line: 1, column: 1 });
  });

  it("keeps the match inside the line", () => {
    expect(clampReveal({ line: 2, column: 8, length: 50 }, 100, len).length).toBe(3);
  });
});

describe("previewScrollTop", () => {
  it("centres line 400 in the viewport", () => {
    // line 400 spans 7980..8000; its middle is 7990; half of 600 is 300.
    expect(previewScrollTop(400, 20, 600)).toBe(7690);
  });

  it("uses 20px lines by default, counts the top padding, and never goes negative", () => {
    expect(previewScrollTop(400, undefined, 600)).toBe(7690);
    expect(previewScrollTop(400, 20, 600, 8)).toBe(7698);
    expect(previewScrollTop(1, 20, 600)).toBe(0);
  });
});
