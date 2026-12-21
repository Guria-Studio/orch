import type { CSSProperties } from "react";
import type { SidebarRow } from "../sidebarModel";

// The checkout and worktree rows' leading icon. A tree holds hundreds of
// rows (NFR-2) and an <svg> per row was a third of its mount time, so the
// row's open button draws the icon as a masked ::before (index.css,
// [data-row-icon]) from these images, set once on the tree's container.
// The shapes are lucide's House and GitBranch (the icons the rows used),
// drawn at the rows' stroke 1.75; rowIcon.test.tsx fails when lucide's
// glyphs change.
type Shape = [tag: string, attrs: Record<string, string>];

export const ROW_ICON_SHAPES: Record<SidebarRow["kind"], Shape[]> = {
  checkout: [
    ["path", { d: "M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8" }],
    ["path", { d: "M3 10a2 2 0 0 1 .709-1.528l7-6a2 2 0 0 1 2.582 0l7 6A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" }],
  ],
  worktree: [
    ["path", { d: "M15 6a9 9 0 0 0-9 9V3" }],
    ["circle", { cx: "18", cy: "6", r: "3" }],
    ["circle", { cx: "6", cy: "18", r: "3" }],
  ],
};

// The idle marker's glyph: lucide's Moon, same reason and same stroke.
export const IDLE_ICON_SHAPES: Shape[] = [["path", { d: "M20.985 12.486a9 9 0 1 1-9.473-9.472c.405-.022.617.46.402.803a6 6 0 0 0 8.268 8.268c.344-.215.825-.004.803.401" }]];

const maskImage =(shapes: Shape[]) => {
  const body = shapes.map(([tag, attrs]) => `<${tag} ${Object.entries(attrs).map(([k, v]) => `${k}='${v}'`).join(" ")}/>`).join("");
  const svg = `<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='1.75' stroke-linecap='round' stroke-linejoin='round'>${body}</svg>`;
  return `url("data:image/svg+xml,${encodeURIComponent(svg)}")`;
};

// On the tree's container (ProjectTree): index.css reads them per row kind.
export const ROW_ICON_VARS = {
  "--row-icon-checkout": maskImage(ROW_ICON_SHAPES.checkout),
  "--row-icon-worktree": maskImage(ROW_ICON_SHAPES.worktree),
  "--row-idle-icon": maskImage(IDLE_ICON_SHAPES),
} as CSSProperties;
