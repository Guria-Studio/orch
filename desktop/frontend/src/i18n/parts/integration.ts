import type { Shape } from "./shape";

// Settings > Review and hooks (shell/SettingsPersonal.tsx): the person's
// consent for Open Code Review and for their hooks.
export const en = {
  "delivery.work.title": "Work branch {branch} against {base}",
  "delivery.work.empty": "Nothing joined yet",
  "delivery.work.commits": { one: "{count} commit", other: "{count} commits" },
  "delivery.work.files": { one: "{count} file", other: "{count} files" },
  "delivery.work.dirty": "The work branch has uncommitted changes: joining tasks can fail. Commit them first",
  "delivery.work.copy_pr": "Copy the PR command",
  "delivery.work.error": "Could not read the branch: {error}",
};

export const es: Shape<typeof en> = {
  "delivery.work.title": "Rama de trabajo {branch} contra {base}",
  "delivery.work.empty": "Todavía no se fusionó nada",
  "delivery.work.commits": { one: "{count} commit", other: "{count} commits" },
  "delivery.work.files": { one: "{count} archivo", other: "{count} archivos" },
  "delivery.work.dirty": "La rama de trabajo tiene cambios sin commit: la fusión puede fallar. Haz commit de ellos antes",
  "delivery.work.copy_pr": "Copiar el comando del PR",
  "delivery.work.error": "No se pudo leer la rama: {error}",
};

export const pt: Shape<typeof en> = {
  "delivery.work.title": "Branch de trabalho {branch} contra {base}",
  "delivery.work.empty": "Nada foi mesclado ainda",
  "delivery.work.commits": { one: "{count} commit", other: "{count} commits" },
  "delivery.work.files": { one: "{count} arquivo", other: "{count} arquivos" },
  "delivery.work.dirty": "O branch de trabalho tem mudanças sem commit: a mesclagem pode falhar. Faça o commit delas antes",
  "delivery.work.copy_pr": "Copiar o comando do PR",
  "delivery.work.error": "Não foi possível ler o branch: {error}",
};
