import type { Shape } from "./shape";

// The tree's row labels, PR states and badge, idle (docs/arch/005-orca-style-sidebar.md,
// i18n parts).
export const en = {
  "rows.no_branch": "no branch",
  "rows.idle": "Idle",
  "rows.agent_fallback": "Agent",
  "rows.attention": "needs attention",
  "rows.task.working": "{agent} working on {task}",
  "rows.task.question": "{agent} waiting: question on {task}",
  "rows.task.stalled": "{agent} stalled on {task}",
  "rows.pr.count": "{count} open pull requests",
  "rows.pr.menu": "Open pull requests",
  "rows.pr.none": "No pull request info",
  "rows.pr.off": "No pull request info: this folder has no forge (no origin, or vcs.provider is local).",
  "rows.pr.no_cli": "No pull request info: the gh / glab command is not installed.",
  "rows.pr.no_auth": "No pull request info: not signed in to the forge. {detail}",
  "rows.pr.unsupported": "No pull request info: the origin is neither GitHub nor GitLab.",
  "rows.pr.error": "No pull request info: the forge could not be read. {detail}",
};

export const es = {
  "rows.no_branch": "sin rama",
  "rows.idle": "Inactivo",
  "rows.agent_fallback": "Agente",
  "rows.attention": "necesita atención",
  "rows.task.working": "{agent} trabajando en {task}",
  "rows.task.question": "{agent} esperando: pregunta en {task}",
  "rows.task.stalled": "{agent} detenido en {task}",
  "rows.pr.count": "{count} pull requests abiertos",
  "rows.pr.menu": "Pull requests abiertos",
  "rows.pr.none": "Sin información de pull requests",
  "rows.pr.off": "Sin información de pull requests: esta carpeta no tiene forge (sin origin, o vcs.provider es local).",
  "rows.pr.no_cli": "Sin información de pull requests: el comando gh / glab no está instalado.",
  "rows.pr.no_auth": "Sin información de pull requests: no hay sesión en el forge. {detail}",
  "rows.pr.unsupported": "Sin información de pull requests: el origin no es GitHub ni GitLab.",
  "rows.pr.error": "Sin información de pull requests: no se pudo leer el forge. {detail}",
} satisfies Shape<typeof en>;

export const pt = {
  "rows.no_branch": "sem branch",
  "rows.idle": "Inativo",
  "rows.agent_fallback": "Agente",
  "rows.attention": "precisa de atenção",
  "rows.task.working": "{agent} trabalhando em {task}",
  "rows.task.question": "{agent} aguardando: pergunta em {task}",
  "rows.task.stalled": "{agent} parado em {task}",
  "rows.pr.count": "{count} pull requests abertos",
  "rows.pr.menu": "Pull requests abertos",
  "rows.pr.none": "Sem informação de pull requests",
  "rows.pr.off": "Sem informação de pull requests: esta pasta não tem forge (sem origin, ou vcs.provider é local).",
  "rows.pr.no_cli": "Sem informação de pull requests: o comando gh / glab não está instalado.",
  "rows.pr.no_auth": "Sem informação de pull requests: sem login no forge. {detail}",
  "rows.pr.unsupported": "Sem informação de pull requests: o origin não é GitHub nem GitLab.",
  "rows.pr.error": "Sem informação de pull requests: não foi possível ler o forge. {detail}",
} satisfies Shape<typeof en>;
