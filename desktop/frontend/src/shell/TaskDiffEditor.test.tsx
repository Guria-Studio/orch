// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

// Monaco never loads in jsdom. The stand-in draws what Monaco's diff editor
// would: each side as a text box, read-only as the options say, and, like
// Monaco, an inline view instead of two columns when the host is narrower than
// the breakpoint and useInlineViewWhenSpaceIsLimited is left on (a jsdom host
// has no width, so it is always "narrow").
const fake = vi.hoisted(() => {
  const log: string[] = [];
  const options: Record<string, unknown>[] = [];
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
        dispose: () => log.push("editor.dispose"),
      }),
    },
  };
  return { log, options, monaco };
});
vi.mock("./monacoSetup", () => ({ monaco: fake.monaco, THEME: "t" }));

import TaskDiffEditor from "./TaskDiffEditor";

const side = (text: string, missing = false) => ({ text, missing, binary: false, tooLarge: false });
const sides = (base: string, head: string) => ({ Base: side(base), Head: side(head) });

afterEach(() => {
  cleanup();
  fake.log.length = 0;
  fake.options.length = 0;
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
});
