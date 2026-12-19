// @vitest-environment jsdom
import { cleanup, render } from "@testing-library/react";
import { GitBranch, House, Moon, type LucideIcon } from "lucide-react";
import { afterEach, describe, expect, it } from "vitest";
import { IDLE_ICON_SHAPES, ROW_ICON_SHAPES, ROW_ICON_VARS } from "./rowIcons";

// The checkout and worktree rows draw their icon from CSS with a copy of
// lucide's glyphs (rowIcons.ts, NFR-2). The copy must stay what lucide draws:
// a lucide upgrade that changes a glyph fails here.

afterEach(cleanup);

const shapesOf = (svg: SVGSVGElement) => [...svg.children].map((el) => [el.tagName, Object.fromEntries([...el.attributes].map((a) => [a.name, a.value]))]);

describe("row icons", () => {
  it.each<["checkout" | "worktree", LucideIcon]>([
    ["checkout", House],
    ["worktree", GitBranch],
  ])("the %s row's icon is lucide's glyph", (kind, Icon) => {
    const svg = render(<Icon />).container.querySelector("svg")!;
    expect(svg.getAttribute("viewBox")).toBe("0 0 24 24");
    expect(ROW_ICON_SHAPES[kind]).toEqual(shapesOf(svg));
  });

  it("the idle marker's icon is lucide's Moon", () => {
    const svg = render(<Moon />).container.querySelector("svg")!;
    expect(IDLE_ICON_SHAPES).toEqual(shapesOf(svg));
    expect((ROW_ICON_VARS as Record<string, string>)["--row-idle-icon"]).toContain(encodeURIComponent("stroke-width='1.75'"));
  });

  it("hands CSS one data image per row kind, stroked like the rows' other icons", () => {
    const vars = ROW_ICON_VARS as Record<string, string>;
    for (const kind of ["checkout", "worktree"] as const) {
      const svg = decodeURIComponent(vars[`--row-icon-${kind}`].replace(/^url\("data:image\/svg\+xml,(.*)"\)$/, "$1"));
      expect(svg).toMatch(/^<svg xmlns='http:\/\/www.w3.org\/2000\/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='1.75' /);
      expect(svg).toContain(`<${ROW_ICON_SHAPES[kind][0][0]} d='${ROW_ICON_SHAPES[kind][0][1].d}'/>`);
    }
  });
});
