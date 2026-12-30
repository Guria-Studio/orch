// @vitest-environment jsdom
import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

// Monaco never loads in jsdom. The stand-in draws what Monaco's diff editor
// would: each side as a text box, read-only as the options say, and, like
// Monaco, an inline view instead of two columns when the host is narrower than
// the breakpoint and useInlineViewWhenSpaceIsLimited is left on (a jsdom host
// has no width, so it is always "narrow").
const fake = vi.hoisted(() => {
  const log: string[] = [];
  const options: Record<string, unknown>[] = [];
  // Like Monaco, the diff is computed after the models are attached: there is
  // no result until then, and onDidUpdateDiff fires once one is ready. The
  // test emits it with emitDiff.
  const state: { result: { quitEarly: boolean } | null; listeners: (() => void)[] } = { result: null, listeners: [] };
  type Uri = { scheme: string; path: string; query?: string };
  // Monaco's registry: one live model per URI.
  const live = new Map<string, Model>();
  type Model = { text: string; uri: Uri; disposed: boolean; dispose: () => void };
  const idOf = (u: Uri) => `${u.scheme}:${u.path}?${u.query ?? ""}`;
  const model = (text: string, uri: Uri): Model => {
    const m: Model = {
      text,
      uri,
      disposed: false,
      dispose: () => {
        m.disposed = true;
        if (live.get(idOf(uri)) === m) live.delete(idOf(uri));
        log.push(`model.dispose ${uri.scheme}:${uri.path}`);
      },
    };
    live.set(idOf(uri), m);
    return m;
  };
  const box = (label: string, text: string, readOnly: boolean) => {
    const el = document.createElement("textarea");
    el.setAttribute("aria-label", label);
    el.value = text;
    el.readOnly = readOnly;
    return el;
  };
  const monaco = {
    Uri: { from: (u: Uri) => u },
    languages: { getLanguages: () => [] },
    editor: {
      getModel: (u: Uri) => live.get(idOf(u)) ?? null,
      createModel: (text: string, _lang: string, uri: Uri) => model(text, uri),
      createDiffEditor: (host: HTMLElement, o: Record<string, unknown>) => (options.push(o), {
        setModel: (m: { original: Model; modified: Model } | null) => {
          log.push(m ? `setModel ${m.original.uri.scheme}:${m.original.uri.path} ${m.modified.uri.scheme}:${m.modified.uri.path}` : "setModel null");
          host.replaceChildren();
          if (!m) return;
          const narrow = host.clientWidth < Number(o.renderSideBySideInlineBreakpoint ?? 900);
          const inline = !o.renderSideBySide || ((o.useInlineViewWhenSpaceIsLimited ?? true) && narrow);
          const view = document.createElement("div");
          view.setAttribute("data-view", inline ? "inline" : "side-by-side");
          view.append(box("before", m.original.text, o.originalEditable !== true), box("after", m.modified.text, o.readOnly === true));
          host.append(view);
        },
        getDiffComputationResult: () => state.result,
        onDidUpdateDiff: (cb: () => void) => {
          state.listeners.push(cb);
          return { dispose: () => state.listeners.splice(state.listeners.indexOf(cb), 1) };
        },
        dispose: () => log.push("editor.dispose"),
        saveViewState: () => "scrolled far",
        restoreViewState: (s: string) => log.push(`restore ${s}`),
      }),
    },
  };
  return { log, options, state, monaco, live };
});
vi.mock("./monacoSetup", () => ({ monaco: fake.monaco, THEME: "t" }));

import TaskDiffEditor from "./TaskDiffEditor";

const side = (text: string, missing = false) => ({ text, missing, binary: false, tooLarge: false });
const sides = (base: string, head: string) => ({ Base: side(base), Head: side(head) });

afterEach(() => {
  cleanup();
  fake.log.length = 0;
  fake.options.length = 0;
  fake.live.clear();
  fake.state.result = null;
  fake.state.listeners.length = 0;
});

const box = (label: string) => screen.getByLabelText(label) as HTMLTextAreaElement;

describe("TaskDiffEditor", () => {
  it("shows the base text on the left and the task's text on the right, neither editable", () => {
    render(<TaskDiffEditor path="a/b.txt" sides={sides("old line", "new line")} />);

    expect(box("before").value).toBe("old line");
    expect(box("after").value).toBe("new line");
    expect(box("before").readOnly).toBe(true);
    expect(box("after").readOnly).toBe(true);
  });

  it("stays side by side in a pane narrower than Monaco's inline breakpoint", () => {
    const { container } = render(<TaskDiffEditor path="a/b.txt" sides={sides("old", "new")} />);

    expect(container.querySelector("[data-view]")?.getAttribute("data-view")).toBe("side-by-side");
  });

  it("shows the new file's sides when another file is chosen", () => {
    const { rerender } = render(<TaskDiffEditor path="a.txt" sides={sides("a0", "a1")} />);
    rerender(<TaskDiffEditor path="b.txt" sides={sides("b0", "b1")} />);

    expect(box("before").value).toBe("b0");
    expect(box("after").value).toBe("b1");
  });

  it("bounds the time Monaco may spend computing the diff", () => {
    render(<TaskDiffEditor path="a.txt" sides={sides("old", "new")} />);

    expect(fake.options[0]?.maxComputationTime).toBeGreaterThan(0);
  });

  it("keeps its models under orch-diff: and disposes the editor and both on unmount", () => {
    const { unmount } = render(<TaskDiffEditor path="a/b.txt" sides={sides("old", "new")} />);
    expect(fake.log).toEqual(["setModel orch-diff:/base/a/b.txt orch-diff:/head/a/b.txt"]);
    fake.log.length = 0;

    unmount();

    expect(fake.log).toEqual(["setModel null", "editor.dispose", "model.dispose orch-diff:/base/a/b.txt", "model.dispose orch-diff:/head/a/b.txt"]);
  });

  // Monaco reports the result after the models are attached, through
  // onDidUpdateDiff; the notice follows the result it then reads.
  const emitDiff = (quitEarly: boolean) =>
    act(() => {
      fake.state.result = { quitEarly };
      for (const cb of [...fake.state.listeners]) cb();
    });
  const timeout = "The diff took longer than 5 s and was not computed";

  it("says the diff was not computed once Monaco reports it quit early, after the models are attached", () => {
    render(<TaskDiffEditor path="a.txt" sides={sides("old", "new")} />);
    expect(fake.log).toEqual(["setModel orch-diff:/base/a.txt orch-diff:/head/a.txt"]);
    expect(screen.queryByText(timeout)).toBeNull();

    emitDiff(true);

    expect(screen.getByRole("status").textContent).toBe(timeout);
  });

  it("says nothing when Monaco finishes the diff, and drops the notice once a later diff completes", () => {
    render(<TaskDiffEditor path="a.txt" sides={sides("old", "new")} />);
    emitDiff(false);
    expect(screen.queryByText(timeout)).toBeNull();

    emitDiff(true);
    expect(screen.getByText(timeout)).toBeTruthy();
    emitDiff(false);
    expect(screen.queryByText(timeout)).toBeNull();
  });

  const uris = () => [...fake.live.values()].map((m) => m.uri);

  it("does not dispose the models of another editor of the same path under another scope", () => {
    render(<TaskDiffEditor path="a.txt" sides={sides("old", "new")} />);
    const task = [...fake.live.values()];
    const second = render(<TaskDiffEditor path="a.txt" scope="file:/r:a.txt" sides={sides("disk", "mine")} />);

    expect(task.map((m) => m.disposed)).toEqual([false, false]);
    expect(fake.live.size).toBe(4);
    second.unmount();
    expect(task.map((m) => m.disposed)).toEqual([false, false]);
  });

  it("names its models as before without a scope", () => {
    render(<TaskDiffEditor path="a/b.txt" sides={sides("old", "new")} />);

    expect(uris()).toEqual([
      { scheme: "orch-diff", path: "/base/a/b.txt" },
      { scheme: "orch-diff", path: "/head/a/b.txt" },
    ]);
  });

  it("names each side for a screen reader when told to", () => {
    render(<TaskDiffEditor path="a.txt" sides={sides("old", "new")} labels={["On disk", "Your text"]} />);

    expect(fake.options[0]).toMatchObject({ originalAriaLabel: "On disk", modifiedAriaLabel: "Your text" });
  });

  it("stops listening to the diff editor on unmount", () => {
    const { unmount } = render(<TaskDiffEditor path="a.txt" sides={sides("old", "new")} />);
    expect(fake.state.listeners).toHaveLength(1);

    unmount();

    expect(fake.state.listeners).toHaveLength(0);
  });
});

describe("TaskDiffEditor read again", () => {
  it("keeps the place in a file whose sides changed, and not across files", () => {
    const view = render(<TaskDiffEditor path="a.txt" sides={sides("one", "two")} />);
    fake.log.length = 0;
    view.rerender(<TaskDiffEditor path="a.txt" sides={sides("one", "three")} />);
    expect(fake.log).toContain("restore scrolled far");
    fake.log.length = 0;
    view.rerender(<TaskDiffEditor path="b.txt" sides={sides("one", "three")} />);
    expect(fake.log.filter((l) => l.startsWith("restore"))).toEqual([]);
  });
});
