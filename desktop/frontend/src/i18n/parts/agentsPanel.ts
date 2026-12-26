import type { Shape } from "./shape";

// The rail's attention dot and its popover, and the agents panel row
// (docs/arch/005-orca-style-sidebar.md C7, C8).
export const en = {
  "agentsPanel.attention.name": { one: "{count} needs you", other: "{count} need you" },
  "agentsPanel.attention.name_more": "{count}+ need you",
  "agentsPanel.attention.title": "Needs you",
  "agentsPanel.attention.reason.question": "Question pending",
  "agentsPanel.attention.reason.stalled": "Agent stalled",
  "agentsPanel.attention.reason.ci_failing": "CI failing",
  "agentsPanel.attention.reason.run_died": "Run died",
  "agentsPanel.attention.reason.blocked": "Blocked",
  "agentsPanel.attention.reason.looping": "Agent looping",
  "agentsPanel.attention.reason.budget_wait": "Waiting for budget",
  "agentsPanel.attention.reason.other": "Needs attention",
  "agentsPanel.working": "{count} working",
  "agentsPanel.waiting": "{count} waiting",
  "agentsPanel.none": "No agents running",
  "agentsPanel.name": "Agents: {working} working, {waiting} waiting",
};

export const es = {
  "agentsPanel.attention.name": { one: "{count} te necesita", other: "{count} te necesitan" },
  "agentsPanel.attention.name_more": "{count}+ te necesitan",
  "agentsPanel.attention.title": "Te necesitan",
  "agentsPanel.attention.reason.question": "Pregunta pendiente",
  "agentsPanel.attention.reason.stalled": "Agente detenido",
  "agentsPanel.attention.reason.ci_failing": "CI fallando",
  "agentsPanel.attention.reason.run_died": "La ejecución murió",
  "agentsPanel.attention.reason.blocked": "Bloqueada",
  "agentsPanel.attention.reason.looping": "Agente en bucle",
  "agentsPanel.attention.reason.budget_wait": "Esperando presupuesto",
  "agentsPanel.attention.reason.other": "Requiere atención",
  "agentsPanel.working": "{count} trabajando",
  "agentsPanel.waiting": "{count} esperando",
  "agentsPanel.none": "Ningún agente en ejecución",
  "agentsPanel.name": "Agentes: {working} trabajando, {waiting} esperando",
} satisfies Shape<typeof en>;

export const pt = {
  "agentsPanel.attention.name": { one: "{count} precisa de você", other: "{count} precisam de você" },
  "agentsPanel.attention.name_more": "{count}+ precisam de você",
  "agentsPanel.attention.title": "Precisam de você",
  "agentsPanel.attention.reason.question": "Pergunta pendente",
  "agentsPanel.attention.reason.stalled": "Agente parado",
  "agentsPanel.attention.reason.ci_failing": "CI falhando",
  "agentsPanel.attention.reason.run_died": "A execução morreu",
  "agentsPanel.attention.reason.blocked": "Bloqueada",
  "agentsPanel.attention.reason.looping": "Agente em loop",
  "agentsPanel.attention.reason.budget_wait": "Esperando orçamento",
  "agentsPanel.attention.reason.other": "Precisa de atenção",
  "agentsPanel.working": "{count} trabalhando",
  "agentsPanel.waiting": "{count} esperando",
  "agentsPanel.none": "Nenhum agente em execução",
  "agentsPanel.name": "Agentes: {working} trabalhando, {waiting} esperando",
} satisfies Shape<typeof en>;
