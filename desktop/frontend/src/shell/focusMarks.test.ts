// A control that takes the browser's outline away says where the focus is some
// other way. What does it on an element around the control, or is not a
// control, is listed here with why.
import { describe, expect, it } from "vitest";
// @ts-ignore: no Node types in this project
import { readFileSync } from "node:fs";

const sources = import.meta.glob("../**/*.tsx", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const bare = /(?<![\w:-])outline-none/;
const mark = /focus(-visible|-within)?:(after:)?(ring|border|bg|outline-(?!none|hidden))/;
// WebKit computes no box-shadow on a native select, so a ring on one is never
// drawn: it takes an outline, a border or a background.
const ring = /focus(-visible|-within)?:ring/;
const drawnOnSelect = /focus(-visible|-within)?:(border|bg|outline-(?!none|hidden))/;

const elsewhere: Record<string, number> = {
  "./Files.tsx": 2, // the name field's box is in the accent colour; the find box is marked around it
  "./Thread.tsx": 1, // the composer's card
  "./TaskOverview.tsx": 1, // the filter's box
  "./Tasks.tsx": 1, // the filter's box
  "./Sidebar.tsx": 1, // the search's box
  "./composerControls.tsx": 1, // the search's box
  "./QuickOpen.tsx": 1, // the dialog's only field, with its caret
  "./Terminal.tsx": 1, // the terminal draws its own cursor
  "./FileEditor.tsx": 1, // the editor's container
  "./QuitDialog.tsx": 1, // the card
  "./RestartConfirm.tsx": 1, // the card
  "./TaskEvidence.tsx": 1, // the viewer
  "./Usage.tsx": 1, // the popover
};

describe("focus marks", () => {
  it("no control loses the outline without another mark", () => {
    const found: Record<string, number> = {};
    for (const [path, text] of Object.entries(sources)) {
      if (path.includes(".test.")) continue;
      const n = text.split("\n").filter((line) => bare.test(line) && !mark.test(line)).length;
      if (n) found[path] = n;
    }
    expect(found).toEqual(elsewhere);
  });

  it("no select is marked by a ring alone", () => {
    const found = Object.entries(sources)
      .filter(([path]) => !path.includes(".test."))
      .flatMap(([path, text]) =>
        text
          .split("<select")
          .slice(1)
          .map((rest) => rest.split(/<option|<\/select>|\{[\w.]+\.map\(/)[0])
          .filter((tag) => ring.test(tag) && !drawnOnSelect.test(tag))
          .map(() => path),
      );
    expect(found).toEqual([]);
  });

  it("marks a search box from around it", () => {
    expect(sources["./composerControls.tsx"]).toContain("focus-within:border-accent");
  });

  // A control without a mark of its own gets the app's purple, not the
  // browser's blue. In the base layer, so every utility on a control wins.
  it("gives every other control the app's own mark", () => {
    const css: string = readFileSync("src/index.css", "utf8");
    expect(css).toMatch(/@layer base \{\s*:focus-visible \{\s*outline: 2px solid var\(--color-accent\);\s*outline-offset: 1px;/);
  });

  it("keeps a list row's mark inside the row, off the badges under it", () => {
    expect(sources["./Tasks.tsx"]).toMatch(/<button type="button" title=\{x\.title\} className="[^"]*focus-visible:-outline-offset-2/);
  });

  // Seen drawn: an inset outline ran over the title's first letter, and the
  // tab strip cut the bottom of an outline around a tab.
  it("leaves room between the row's mark and its title", () => {
    expect(sources["./Tasks.tsx"]).toMatch(/<button type="button" title=\{x\.title\} className="-mx-1 block w-\[calc\(100%\+0\.5rem\)\][^"]* px-1 /);
  });

  it("draws a tab's mark inside the strip that would cut it", () => {
    const tab = sources["./TabBar.tsx"].slice(sources["./TabBar.tsx"].indexOf('role="tab"'));
    expect(tab.slice(0, tab.indexOf("<span"))).toContain("focus-visible:-outline-offset-2");
  });
});
