import type { Shape } from "./shape";

// The home screen: each folder's status, what needs a person, the agents at
// work and the conversations (shell/Home.tsx). Its buttons reuse shell.*.
export const en = {
  "home.folders": "Folders",
  "home.open_tasks": "Open {name}'s tasks",
  "home.engine.running": "running",
  "home.engine.slots": "{used}/{max} slots",
  "home.engine.idle": "not running",
  "home.engine.reading": "reading…",
  "home.engine.unknown": "status unknown",
  "home.forge.local": "local merges",
  "home.no_orch": "no orch",
  "home.unavailable": "couldn't open",
  "home.quota": "Quota",
  "home.quota.paused": "paused",

  "home.attention.title": "Needs attention",
  "home.attention.none": "Nothing needs you right now.",
  "home.attention.blocked": "blocked: {reason}",
  "home.attention.blocked_plain": "blocked",
  "home.attention.stalled": "stalled: the agent went silent",
  "home.attention.ci": "CI failed",
  "home.attention.budget": "waiting for the {provider} budget, resets in {time}",
  "home.attention.budget_plain": "waiting for the {provider} budget",

  "home.working.title": "Working",
  "home.working.none": "No agent is working.",
  "home.working.attempt": "attempt {n}/{max}",
  "home.working.attempt_plain": "attempt {n}",

  "home.conversations.title": "Conversations",
  "home.conversations.none": "No conversations yet.",

  "home.hint.new": "new conversation",
  "home.hint.add": "add folder",
  "home.hint.search": "search",
  "home.hint.settings": "settings",

  "home.servers.title": "Servers",
  "home.servers.manage": "Manage",
  "home.servers.connect_first": "Connect to a server",
  "home.servers.review": "Review",
  "home.servers.waiting": "waiting for you",
};

export const es = {
  "home.folders": "Carpetas",
  "home.open_tasks": "Abrir las tareas de {name}",
  "home.engine.running": "en marcha",
  "home.engine.slots": "{used}/{max} slots",
  "home.engine.idle": "detenido",
  "home.engine.reading": "leyendo…",
  "home.engine.unknown": "estado desconocido",
  "home.forge.local": "merges locales",
  "home.no_orch": "sin orch",
  "home.unavailable": "no se pudo abrir",
  "home.quota": "Cuota",
  "home.quota.paused": "en pausa",

  "home.attention.title": "Requiere atención",
  "home.attention.none": "Nada requiere tu atención ahora.",
  "home.attention.blocked": "bloqueada: {reason}",
  "home.attention.blocked_plain": "bloqueada",
  "home.attention.stalled": "atascada: el agente dejó de escribir",
  "home.attention.ci": "Falló el CI",
  "home.attention.budget": "esperando el presupuesto de {provider}, se renueva en {time}",
  "home.attention.budget_plain": "esperando el presupuesto de {provider}",

  "home.working.title": "Trabajando",
  "home.working.none": "Ningún agente está trabajando.",
  "home.working.attempt": "intento {n}/{max}",
  "home.working.attempt_plain": "intento {n}",

  "home.conversations.title": "Conversaciones",
  "home.conversations.none": "Todavía no hay conversaciones.",

  "home.hint.new": "nueva conversación",
  "home.hint.add": "agregar carpeta",
  "home.hint.search": "buscar",
  "home.hint.settings": "ajustes",

  "home.servers.title": "Servidores",
  "home.servers.manage": "Administrar",
  "home.servers.connect_first": "Conectarse a un servidor",
  "home.servers.review": "Revisar",
  "home.servers.waiting": "espera tu respuesta",
} satisfies Shape<typeof en>;

export const pt = {
  "home.folders": "Pastas",
  "home.open_tasks": "Abrir as tarefas de {name}",
  "home.engine.running": "rodando",
  "home.engine.slots": "{used}/{max} slots",
  "home.engine.idle": "parado",
  "home.engine.reading": "lendo…",
  "home.engine.unknown": "estado desconhecido",
  "home.forge.local": "merges locais",
  "home.no_orch": "sem orch",
  "home.unavailable": "não abriu",
  "home.quota": "Cota",
  "home.quota.paused": "pausado",

  "home.attention.title": "Precisa de atenção",
  "home.attention.none": "Nada precisa de você agora.",
  "home.attention.blocked": "bloqueada: {reason}",
  "home.attention.blocked_plain": "bloqueada",
  "home.attention.stalled": "travada: o agente parou de escrever",
  "home.attention.ci": "O CI falhou",
  "home.attention.budget": "esperando o orçamento de {provider}, renova em {time}",
  "home.attention.budget_plain": "esperando o orçamento de {provider}",

  "home.working.title": "Trabalhando",
  "home.working.none": "Nenhum agente está trabalhando.",
  "home.working.attempt": "tentativa {n}/{max}",
  "home.working.attempt_plain": "tentativa {n}",

  "home.conversations.title": "Conversas",
  "home.conversations.none": "Ainda não há conversas.",

  "home.hint.new": "nova conversa",
  "home.hint.add": "adicionar pasta",
  "home.hint.search": "buscar",
  "home.hint.settings": "ajustes",

  "home.servers.title": "Servidores",
  "home.servers.manage": "Gerenciar",
  "home.servers.connect_first": "Conectar a um servidor",
  "home.servers.review": "Revisar",
  "home.servers.waiting": "aguarda sua resposta",
} satisfies Shape<typeof en>;
