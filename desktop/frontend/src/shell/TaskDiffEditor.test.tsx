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
  type Uri = { scheme: string; path: string };
  type Model = { text: string; uri: Uri; dispose: () => void };
  const model = (text: string, uri: Uri): Model => ({ text, uri, dispose: () => log.push(`model.dispose ${uri.scheme}:${uri.path}`) });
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
      getModel: () => null,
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
      }),
    },
  };
  return { log, options, state, monaco };
});
vi.mock("./monacoSetup", () => ({ monaco: fake.monaco, THEME: "t" }));

import TaskDiffEditor from "./TaskDiffEditor";

const side = (text: string, missing = false) => ({ text, missing, binary: false, tooLarge: false });
const sides = (base: string, head: string) => ({ Base: side(base), Head: side(head) });

afterEach(() => {
  cleanup();
  fake.log.length = 0;
  fake.options.length = 0;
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

  it("stops listening to the diff editor on unmount", () => {
    const { unmount } = render(<TaskDiffEditor path="a.txt" sides={sides("old", "new")} />);
    expect(fake.state.listeners).toHaveLength(1);

    unmount();

    expect(fake.state.listeners).toHaveLength(0);
  });
});
