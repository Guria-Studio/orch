import type { Shape } from "./shape";

// The rail's attention dot and its popover, and the agents panel row
// (docs/arch/005-orca-style-sidebar.md C7, C8).
export const en = {
  "agentsPanel.attention.name": { one: "{count} task needs you", other: "{count} tasks need you" },
  "agentsPanel.attention.title": "Needs you",
  "agentsPanel.attention.reason.question": "Question pending",
  "agentsPanel.attention.reason.stalled": "Agent stalled",
  "agentsPanel.attention.reason.ci_failing": "CI failing",
  "agentsPanel.working": "{count} working",
  "agentsPanel.waiting": "{count} waiting",
  "agentsPanel.none": "No agents running",
  "agentsPanel.name": "Agents: {working} working, {waiting} waiting",
};

export const es = {
  "agentsPanel.attention.name": { one: "{count} tarea te necesita", other: "{count} tareas te necesitan" },
  "agentsPanel.attention.title": "Te necesitan",
  "agentsPanel.attention.reason.question": "Pregunta pendiente",
  "agentsPanel.attention.reason.stalled": "Agente detenido",
  "agentsPanel.attention.reason.ci_failing": "CI fallando",
  "agentsPanel.working": "{count} trabajando",
  "agentsPanel.waiting": "{count} esperando",
  "agentsPanel.none": "Ningún agente en ejecución",
  "agentsPanel.name": "Agentes: {working} trabajando, {waiting} esperando",
} satisfies Shape<typeof en>;

export const pt = {
  "agentsPanel.attention.name": { one: "{count} tarefa precisa de você", other: "{count} tarefas precisam de você" },
  "agentsPanel.attention.title": "Precisam de você",
  "agentsPanel.attention.reason.question": "Pergunta pendente",
  "agentsPanel.attention.reason.stalled": "Agente parado",
  "agentsPanel.attention.reason.ci_failing": "CI falhando",
  "agentsPanel.working": "{count} trabalhando",
  "agentsPanel.waiting": "{count} esperando",
  "agentsPanel.none": "Nenhum agente em execução",
  "agentsPanel.name": "Agentes: {working} trabalhando, {waiting} esperando",
} satisfies Shape<typeof en>;
