import type { Shape } from "./shape";

// The footer's items (shell/statusbar/): quota, agents, refresh and the "more"
// menu. Later phases add their own words here.
export const en = {
  "statusbar.quota.five_hour": "5h",
  "statusbar.quota.week": "wk",
  "statusbar.quota.no_data": "—",
  "statusbar.quota.resets_in": "resets in {time}",
  "statusbar.quota.near": "near limit",
  "statusbar.quota.at": "at limit",
  "statusbar.quota.label": "{name} quota: {detail}",
  "statusbar.quota.label_level": "{name} quota: {detail}, {level}",
  "statusbar.quota.label_none": "{name} quota: no data",

  "statusbar.agents.not_found": { one: "{count} not found", other: "{count} not found" },
  "statusbar.agents.one_not_found": "{name} not found",
  "statusbar.agents.label": "Agent CLIs: {found} found, {missing}",

  "statusbar.refresh": "Refresh",
  "statusbar.refreshing": "Refreshing",
  "statusbar.spend.today": "{today} today",
  "statusbar.spend.week": "{week} wk",
  "statusbar.spend.week_budget": "{week} / {budget} wk",
  "statusbar.spend.label": "Spend: {detail}",

  "statusbar.server.connecting": "connecting",
  "statusbar.server.connected": "connected",
  "statusbar.server.reconnecting": "reconnecting",
  "statusbar.server.offline": "offline",
  "statusbar.server.summary": "{connected}/{total} servers",
  "statusbar.server.label": "Server {name}: {state}. Show its sessions",
  "statusbar.server.label_reason": "Server {name}: {state}, {reason}. Show its sessions",
  "statusbar.server.label_summary": "{connected} of {total} servers connected. Show servers",
  "statusbar.sessions": { one: "{count} session", other: "{count} sessions" },
  "statusbar.as_of": "as of {time}",

  "statusbar.terminals": { one: "{count} terminal", other: "{count} terminals" },
  "statusbar.terminals.label": "{count} terminals. Show the terminal",

  "statusbar.branch.worktree": "worktree",
  "statusbar.branch.checkout": "checkout",
  "statusbar.branch.label": "Branch {branch}, {kind}. Show Source Control",

  "statusbar.more": "More",
};

export const es = {
  "statusbar.quota.five_hour": "5h",
  "statusbar.quota.week": "sem",
  "statusbar.quota.no_data": "—",
  "statusbar.quota.resets_in": "se restablece en {time}",
  "statusbar.quota.near": "cerca del límite",
  "statusbar.quota.at": "en el límite",
  "statusbar.quota.label": "Cuota de {name}: {detail}",
  "statusbar.quota.label_level": "Cuota de {name}: {detail}, {level}",
  "statusbar.quota.label_none": "Cuota de {name}: sin datos",

  "statusbar.agents.not_found": { one: "{count} no encontrado", other: "{count} no encontrados" },
  "statusbar.agents.one_not_found": "{name} no encontrado",
  "statusbar.agents.label": "CLIs de agentes: {found} encontrados, {missing}",

  "statusbar.refresh": "Actualizar",
  "statusbar.refreshing": "Actualizando",
  "statusbar.spend.today": "{today} hoy",
  "statusbar.spend.week": "{week} sem",
  "statusbar.spend.week_budget": "{week} / {budget} sem",
  "statusbar.spend.label": "Gasto: {detail}",

  "statusbar.server.connecting": "conectando",
  "statusbar.server.connected": "conectado",
  "statusbar.server.reconnecting": "reconectando",
  "statusbar.server.offline": "sin conexión",
  "statusbar.server.summary": "{connected}/{total} servidores",
  "statusbar.server.label": "Servidor {name}: {state}. Ver sus sesiones",
  "statusbar.server.label_reason": "Servidor {name}: {state}, {reason}. Ver sus sesiones",
  "statusbar.server.label_summary": "{connected} de {total} servidores conectados. Ver servidores",
  "statusbar.sessions": { one: "{count} sesión", other: "{count} sesiones" },
  "statusbar.as_of": "a las {time}",

  "statusbar.terminals": { one: "{count} terminal", other: "{count} terminales" },
  "statusbar.terminals.label": "{count} terminales. Ver la terminal",

  "statusbar.branch.worktree": "worktree",
  "statusbar.branch.checkout": "checkout",
  "statusbar.branch.label": "Rama {branch}, {kind}. Ver el control de código",

  "statusbar.more": "Más",
} satisfies Shape<typeof en>;

export const pt = {
  "statusbar.quota.five_hour": "5h",
  "statusbar.quota.week": "sem",
  "statusbar.quota.no_data": "—",
  "statusbar.quota.resets_in": "reinicia em {time}",
  "statusbar.quota.near": "perto do limite",
  "statusbar.quota.at": "no limite",
  "statusbar.quota.label": "Cota de {name}: {detail}",
  "statusbar.quota.label_level": "Cota de {name}: {detail}, {level}",
  "statusbar.quota.label_none": "Cota de {name}: sem dados",

  "statusbar.agents.not_found": { one: "{count} não encontrado", other: "{count} não encontrados" },
  "statusbar.agents.one_not_found": "{name} não encontrado",
  "statusbar.agents.label": "CLIs de agentes: {found} encontrados, {missing}",

  "statusbar.refresh": "Atualizar",
  "statusbar.refreshing": "Atualizando",
  "statusbar.spend.today": "{today} hoje",
  "statusbar.spend.week": "{week} sem",
  "statusbar.spend.week_budget": "{week} / {budget} sem",
  "statusbar.spend.label": "Gasto: {detail}",

  "statusbar.server.connecting": "conectando",
  "statusbar.server.connected": "conectado",
  "statusbar.server.reconnecting": "reconectando",
  "statusbar.server.offline": "offline",
  "statusbar.server.summary": "{connected}/{total} servidores",
  "statusbar.server.label": "Servidor {name}: {state}. Ver as sessões",
  "statusbar.server.label_reason": "Servidor {name}: {state}, {reason}. Ver as sessões",
  "statusbar.server.label_summary": "{connected} de {total} servidores conectados. Ver servidores",
  "statusbar.sessions": { one: "{count} sessão", other: "{count} sessões" },
  "statusbar.as_of": "às {time}",

  "statusbar.terminals": { one: "{count} terminal", other: "{count} terminais" },
  "statusbar.terminals.label": "{count} terminais. Ver o terminal",

  "statusbar.branch.worktree": "worktree",
  "statusbar.branch.checkout": "checkout",
  "statusbar.branch.label": "Branch {branch}, {kind}. Ver o controle de código",

  "statusbar.more": "Mais",
} satisfies Shape<typeof en>;
