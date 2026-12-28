// A control that takes the browser's outline away says where the focus is some
// other way. What does it on an element around the control, or is not a
// control, is listed here with why.
import { describe, expect, it } from "vitest";

const sources = import.meta.glob("../**/*.tsx", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const bare = /(?<![\w:-])outline-none/;
const mark = /focus(-visible|-within)?:(after:)?(ring|border|bg)/;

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

  it("marks a search box from around it", () => {
    expect(sources["./composerControls.tsx"]).toContain("focus-within:border-accent/60");
  });
});
