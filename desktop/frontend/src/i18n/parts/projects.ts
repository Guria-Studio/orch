import type { Shape } from "./shape";

// The project tree's host headers, avatar and orch markers and warnings
// (docs/arch/005-orca-style-sidebar.md, i18n parts).
export const en = {
  "projects.count": "{count} projects",
  "projects.orch": "orch project",
  "projects.warning": "Cannot read this project",
  "projects.stale.note": "Last known · {since}",
  "projects.stale.label": "Last known data from {since}: the rows of {server} are not current",
  "projects.stale.warning": "The server is offline: this project shows its last known rows",
};

export const es = {
  "projects.count": "{count} proyectos",
  "projects.orch": "proyecto orch",
  "projects.warning": "No se puede leer este proyecto",
  "projects.stale.note": "Último conocido · {since}",
  "projects.stale.label": "Datos conocidos de {since}: las filas de {server} no están actualizadas",
  "projects.stale.warning": "El servidor está sin conexión: este proyecto muestra sus últimas filas conocidas",
} satisfies Shape<typeof en>;

export const pt = {
  "projects.count": "{count} projetos",
  "projects.orch": "projeto orch",
  "projects.warning": "Não foi possível ler este projeto",
  "projects.stale.note": "Último conhecido · {since}",
  "projects.stale.label": "Dados conhecidos de {since}: as linhas de {server} não estão atualizadas",
  "projects.stale.warning": "O servidor está sem conexão: este projeto mostra suas últimas linhas conhecidas",
} satisfies Shape<typeof en>;
