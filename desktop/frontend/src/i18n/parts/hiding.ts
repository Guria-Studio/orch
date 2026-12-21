import type { Shape } from "./shape";

// The "Hiding N worktrees" row's copy (docs/arch/005-orca-style-sidebar.md).
export const en = {
  "hiding.label": { one: "Hiding {count} worktree", other: "Hiding {count} worktrees" },
  "hiding.show": { one: "Show {count} hidden worktree", other: "Show {count} hidden worktrees" },
  "hiding.dismiss": "Dismiss",
};

export const es = {
  "hiding.label": { one: "Ocultando {count} worktree", other: "Ocultando {count} worktrees" },
  "hiding.show": { one: "Mostrar {count} worktree oculto", other: "Mostrar {count} worktrees ocultos" },
  "hiding.dismiss": "Descartar",
} satisfies Shape<typeof en>;

export const pt = {
  "hiding.label": { one: "Ocultando {count} worktree", other: "Ocultando {count} worktrees" },
  "hiding.show": { one: "Mostrar {count} worktree oculto", other: "Mostrar {count} worktrees ocultos" },
  "hiding.dismiss": "Dispensar",
} satisfies Shape<typeof en>;
