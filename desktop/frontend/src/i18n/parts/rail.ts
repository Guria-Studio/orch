import type { Shape } from "./shape";

// The icon rail (shell/Rail.tsx): each view's name, which is its accessible name
// and its tooltip. A shortcut is drawn as a Kbd beside the name, never in the
// text. Projects is a toggle, so its name says what a click will do.
export const en = {
  "rail.label": "Views",
  "rail.projects.hide": "Hide projects panel",
  "rail.projects.show": "Show projects panel",
  "rail.tasks": "Tasks",
  "rail.quality": "Quality",
  "rail.agents": "Agents",
  "rail.skills": "Skills",
  "rail.settings": "Settings",
};

export const es = {
  "rail.label": "Vistas",
  "rail.projects.hide": "Ocultar panel de proyectos",
  "rail.projects.show": "Mostrar panel de proyectos",
  "rail.tasks": "Tareas",
  "rail.quality": "Calidad",
  "rail.agents": "Agentes",
  "rail.skills": "Skills",
  "rail.settings": "Ajustes",
} satisfies Shape<typeof en>;

export const pt = {
  "rail.label": "Visões",
  "rail.projects.hide": "Ocultar painel de projetos",
  "rail.projects.show": "Mostrar painel de projetos",
  "rail.tasks": "Tarefas",
  "rail.quality": "Qualidade",
  "rail.agents": "Agentes",
  "rail.skills": "Skills",
  "rail.settings": "Ajustes",
} satisfies Shape<typeof en>;
