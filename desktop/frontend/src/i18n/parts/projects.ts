import type { Shape } from "./shape";

// The project tree's host headers, avatar and orch markers and warnings
// (docs/arch/005-orca-style-sidebar.md, i18n parts).
export const en = {
  "projects.count": "{count} projects",
  "projects.orch": "orch project",
  "projects.warning": "Cannot read this project",
};

export const es = {
  "projects.count": "{count} proyectos",
  "projects.orch": "proyecto orch",
  "projects.warning": "No se puede leer este proyecto",
} satisfies Shape<typeof en>;

export const pt = {
  "projects.count": "{count} projetos",
  "projects.orch": "projeto orch",
  "projects.warning": "Não foi possível ler este projeto",
} satisfies Shape<typeof en>;
