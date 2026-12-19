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
  "statusbar.more": "Mais",
} satisfies Shape<typeof en>;
