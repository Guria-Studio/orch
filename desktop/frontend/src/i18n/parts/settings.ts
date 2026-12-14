import type { Shape } from "./shape";

// The Settings page (its Language section lives in common).
export const en = {
  "settings.title": "Settings",
  "settings.section.folders": "Folders",
  "settings.section.servers": "Servers",
  "settings.servers.hint": "The machines you work on over ssh. Connect one to add its folders, open a terminal there or attach to the sessions it keeps.",
  "settings.section.agents": "Agents",
  "settings.section.usage": "Usage",
  "settings.section.terminal": "Terminal",
  "settings.section.notifications": "Notifications",
  "settings.section.vault": "NSD vault",
  "settings.section.shortcuts": "Shortcuts",
  "settings.section.about": "About",

  "settings.folders.hint": "Any folder: a code repository, or an orch project (its tasks show too).",

  "settings.agents.hint": "The agent a new conversation starts with. You can still change it in the conversation.",
  "settings.agents.default": "Default agent",
  "settings.agents.default_hint": "agent or agent/model. Empty uses the last one you picked.",

  "settings.usage.hint": "A card in the sidebar for each AI CLI connected here (on your PATH or set up in your home folder).",
  "settings.usage.looking": "Looking for CLIs…",
  "settings.usage.none": "No AI CLI found.",
  "settings.usage.connected_via": "Connected via {via}",
  "settings.usage.not_found": "Not found on this machine",
  "settings.usage.switch": "{name} usage",
  "settings.usage.live": "Live Claude usage",
  "settings.usage.live_hint":
    "Reads your Claude login token from the macOS Keychain / ~/.claude credentials and asks Anthropic for your usage numbers (5 hours and week); the token stays on this machine and is never shown or stored by orch. Uses an undocumented endpoint, at most once a minute. Off by default.",
  "settings.usage.percentages":
    "Percentages exist for Codex (read from its session log), for Claude (live, if enabled above, or what orch saw while dispatching) and for Muse once orch has dispatched to it. The others expose no limits on this machine, so their card says so.",
  "settings.usage.spend":
    "Pi and OpenCode bill per token: their card shows what they spent today and in the last 7 days (read from their own logs), against the weekly budget set here. Empty or 0 is no budget. A login that uses your Claude or Codex subscription counts against that CLI's quota instead.",
  "settings.budget.label": "Weekly budget (USD)",
  "settings.budget.placeholder": "None",
  "settings.budget.aria": "{name} weekly budget (USD)",

  "settings.terminal.hint": "A new terminal tab opens a login shell in the folder in use.",
  "settings.terminal.shell": "Shell",
  "settings.terminal.shell_hint": "Its full path. Empty uses your $SHELL.",
  "settings.terminal.font": "Font size",
  "settings.terminal.font_hint": "8 to 32 px. Empty is 12.",

  "settings.notifications.hint": "orch checks the folders every 15 seconds.",
  "settings.notifications.system": "System notifications",
  "settings.notifications.system_hint": "When a project has blocked tasks that need you, and when a run finishes.",

  "settings.vault.hint": "The Onboard NSD notes, read-only, as a graph in the app.",
  "settings.vault.url": "Base URL",
  "settings.vault.url_hint": "https, or http for localhost. Example: https://onboard.cndr.me",
  "settings.vault.token": "Token",
  "settings.vault.token_saved": "Token saved",
  "settings.vault.token_unsaved": "Not saved yet",
  "settings.vault.paste": "Paste the token",
  "settings.vault.token_aria": "Vault token",
  "settings.vault.replace": "Replace",
  "settings.vault.test": "Test connection",
  "settings.vault.connected": { one: "Connected: {count} note.", other: "Connected: {count} notes." },
  "settings.vault.connected_indexed": { one: "Connected: {count} note, indexed {when}.", other: "Connected: {count} notes, indexed {when}." },
  "settings.vault.not_configured": "Not configured: add the address and the token.",
  "settings.vault.storage":
    "The token is stored locally on this machine, in a file only your user can read (it is not encrypted), and is used read-only to read notes. It is sent only to the address above, never shown again, and never written to desktop.json.",
  "settings.vault.advanced": "Advanced: when nothing is saved here, the app reads the {url} and {token} environment variables.",

  "settings.about.file": "Settings file",
  "settings.about.not_on_path": "Not on PATH: conversations run without orch's tools.",
};

export const es = {
  "settings.title": "Ajustes",
  "settings.section.folders": "Carpetas",
  "settings.section.servers": "Servidores",
  "settings.servers.hint": "Las máquinas en las que trabajas por ssh. Conecta una para agregar sus carpetas, abrir una terminal allí o retomar las sesiones que mantiene.",
  "settings.section.agents": "Agentes",
  "settings.section.usage": "Uso",
  "settings.section.terminal": "Terminal",
  "settings.section.notifications": "Notificaciones",
  "settings.section.vault": "Vault NSD",
  "settings.section.shortcuts": "Atajos",
  "settings.section.about": "Acerca de",

  "settings.folders.hint": "Cualquier carpeta: un repositorio de código, o un proyecto de orch (también muestra sus tareas).",

  "settings.agents.hint": "El agente con el que empieza una conversación nueva. Puedes cambiarlo en la conversación.",
  "settings.agents.default": "Agente predeterminado",
  "settings.agents.default_hint": "agente o agente/modelo. Vacío usa el último que elegiste.",

  "settings.usage.hint": "Una tarjeta en la barra lateral por cada CLI de IA conectada aquí (en tu PATH o configurada en tu carpeta personal).",
  "settings.usage.looking": "Buscando CLIs…",
  "settings.usage.none": "No se encontró ninguna CLI de IA.",
  "settings.usage.connected_via": "Conectada vía {via}",
  "settings.usage.not_found": "No encontrada en esta máquina",
  "settings.usage.switch": "Uso de {name}",
  "settings.usage.live": "Uso de Claude en vivo",
  "settings.usage.live_hint":
    "Lee el token de tu sesión de Claude del Llavero de macOS / las credenciales de ~/.claude y le pide a Anthropic tus cifras de uso (5 horas y semana); el token se queda en esta máquina y orch nunca lo muestra ni lo guarda. Usa un endpoint no documentado, como mucho una vez por minuto. Apagado por defecto.",
  "settings.usage.percentages":
    "Hay porcentajes para Codex (leídos de su log de sesión), para Claude (en vivo, si lo activas arriba, o lo que orch vio al despachar) y para Muse una vez que orch le despachó trabajo. Las demás no exponen límites en esta máquina, y su tarjeta lo dice.",
  "settings.usage.spend":
    "Pi y OpenCode cobran por token: su tarjeta muestra lo que gastaron hoy y en los últimos 7 días (leído de sus propios logs), contra el presupuesto semanal que se fija aquí. Vacío o 0 es sin presupuesto. Una sesión que usa tu suscripción de Claude o Codex cuenta contra la cuota de esa CLI.",
  "settings.budget.label": "Presupuesto semanal (USD)",
  "settings.budget.placeholder": "Ninguno",
  "settings.budget.aria": "Presupuesto semanal de {name} (USD)",

  "settings.terminal.hint": "Una pestaña de terminal nueva abre una shell de login en la carpeta en uso.",
  "settings.terminal.shell": "Shell",
  "settings.terminal.shell_hint": "Su ruta completa. Vacío usa tu $SHELL.",
  "settings.terminal.font": "Tamaño de letra",
  "settings.terminal.font_hint": "De 8 a 32 px. Vacío es 12.",

  "settings.notifications.hint": "orch revisa las carpetas cada 15 segundos.",
  "settings.notifications.system": "Notificaciones del sistema",
  "settings.notifications.system_hint": "Cuando un proyecto tiene tareas bloqueadas que te necesitan, y cuando termina un run.",

  "settings.vault.hint": "Las notas de Onboard NSD, de solo lectura, como un grafo en la app.",
  "settings.vault.url": "URL base",
  "settings.vault.url_hint": "https, o http para localhost. Ejemplo: https://onboard.cndr.me",
  "settings.vault.token": "Token",
  "settings.vault.token_saved": "Token guardado",
  "settings.vault.token_unsaved": "Todavía no se guardó",
  "settings.vault.paste": "Pega el token",
  "settings.vault.token_aria": "Token del vault",
  "settings.vault.replace": "Reemplazar",
  "settings.vault.test": "Probar conexión",
  "settings.vault.connected": { one: "Conectado: {count} nota.", other: "Conectado: {count} notas." },
  "settings.vault.connected_indexed": { one: "Conectado: {count} nota, indexada {when}.", other: "Conectado: {count} notas, indexadas {when}." },
  "settings.vault.not_configured": "Sin configurar: agrega la dirección y el token.",
  "settings.vault.storage":
    "El token se guarda localmente en esta máquina, en un archivo que solo tu usuario puede leer (no está cifrado), y se usa en solo lectura para leer notas. Se envía solo a la dirección de arriba, no se vuelve a mostrar y nunca se escribe en desktop.json.",
  "settings.vault.advanced": "Avanzado: si aquí no hay nada guardado, la app lee las variables de entorno {url} y {token}.",

  "settings.about.file": "Archivo de ajustes",
  "settings.about.not_on_path": "No está en el PATH: las conversaciones corren sin las herramientas de orch.",
} satisfies Shape<typeof en>;

export const pt = {
  "settings.title": "Ajustes",
  "settings.section.folders": "Pastas",
  "settings.section.servers": "Servidores",
  "settings.servers.hint": "As máquinas em que você trabalha por ssh. Conecte uma para adicionar as pastas dela, abrir um terminal lá ou retomar as sessões que ela mantém.",
  "settings.section.agents": "Agentes",
  "settings.section.usage": "Uso",
  "settings.section.terminal": "Terminal",
  "settings.section.notifications": "Notificações",
  "settings.section.vault": "Vault NSD",
  "settings.section.shortcuts": "Atalhos",
  "settings.section.about": "Sobre",

  "settings.folders.hint": "Qualquer pasta: um repositório de código, ou um projeto do orch (as tarefas dele também aparecem).",

  "settings.agents.hint": "O agente com que uma conversa nova começa. Você ainda pode trocá-lo na conversa.",
  "settings.agents.default": "Agente padrão",
  "settings.agents.default_hint": "agente ou agente/modelo. Vazio usa o último que você escolheu.",

  "settings.usage.hint": "Um cartão na barra lateral para cada CLI de IA conectada aqui (no seu PATH ou configurada na sua pasta pessoal).",
  "settings.usage.looking": "Procurando CLIs…",
  "settings.usage.none": "Nenhuma CLI de IA encontrada.",
  "settings.usage.connected_via": "Conectada via {via}",
  "settings.usage.not_found": "Não encontrada nesta máquina",
  "settings.usage.switch": "Uso do {name}",
  "settings.usage.live": "Uso do Claude ao vivo",
  "settings.usage.live_hint":
    "Lê o token do seu login do Claude nas Chaves do macOS / nas credenciais de ~/.claude e pede à Anthropic seus números de uso (5 horas e semana); o token fica nesta máquina e o orch nunca o mostra nem o guarda. Usa um endpoint não documentado, no máximo uma vez por minuto. Desligado por padrão.",
  "settings.usage.percentages":
    "Há porcentagens para o Codex (lidas do log de sessão dele), para o Claude (ao vivo, se ativado acima, ou o que o orch viu ao despachar) e para o Muse depois que o orch despachou para ele. As outras não expõem limites nesta máquina, e o cartão delas diz isso.",
  "settings.usage.spend":
    "Pi e OpenCode cobram por token: o cartão deles mostra o que gastaram hoje e nos últimos 7 dias (lido dos próprios logs), contra o orçamento semanal definido aqui. Vazio ou 0 é sem orçamento. Um login que usa sua assinatura do Claude ou do Codex conta contra a cota dessa CLI.",
  "settings.budget.label": "Orçamento semanal (USD)",
  "settings.budget.placeholder": "Nenhum",
  "settings.budget.aria": "Orçamento semanal do {name} (USD)",

  "settings.terminal.hint": "Uma aba de terminal nova abre um shell de login na pasta em uso.",
  "settings.terminal.shell": "Shell",
  "settings.terminal.shell_hint": "O caminho completo. Vazio usa o seu $SHELL.",
  "settings.terminal.font": "Tamanho da fonte",
  "settings.terminal.font_hint": "De 8 a 32 px. Vazio é 12.",

  "settings.notifications.hint": "O orch verifica as pastas a cada 15 segundos.",
  "settings.notifications.system": "Notificações do sistema",
  "settings.notifications.system_hint": "Quando um projeto tem tarefas bloqueadas que precisam de você, e quando um run termina.",

  "settings.vault.hint": "As notas do Onboard NSD, somente leitura, como um grafo no app.",
  "settings.vault.url": "URL base",
  "settings.vault.url_hint": "https, ou http para localhost. Exemplo: https://onboard.cndr.me",
  "settings.vault.token": "Token",
  "settings.vault.token_saved": "Token salvo",
  "settings.vault.token_unsaved": "Ainda não salvo",
  "settings.vault.paste": "Cole o token",
  "settings.vault.token_aria": "Token do vault",
  "settings.vault.replace": "Substituir",
  "settings.vault.test": "Testar conexão",
  "settings.vault.connected": { one: "Conectado: {count} nota.", other: "Conectado: {count} notas." },
  "settings.vault.connected_indexed": { one: "Conectado: {count} nota, indexada {when}.", other: "Conectado: {count} notas, indexadas {when}." },
  "settings.vault.not_configured": "Não configurado: adicione o endereço e o token.",
  "settings.vault.storage":
    "O token fica guardado localmente nesta máquina, em um arquivo que só o seu usuário pode ler (não é criptografado), e é usado somente para ler notas. Ele é enviado só para o endereço acima, nunca é mostrado de novo e nunca é escrito no desktop.json.",
  "settings.vault.advanced": "Avançado: quando nada está salvo aqui, o app lê as variáveis de ambiente {url} e {token}.",

  "settings.about.file": "Arquivo de ajustes",
  "settings.about.not_on_path": "Não está no PATH: as conversas rodam sem as ferramentas do orch.",
} satisfies Shape<typeof en>;
