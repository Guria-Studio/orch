import type { Shape } from "./shape";

// The question before quitting (shell/QuitDialog.tsx). Loaded with it
// (i18n/quit.ts).
export const en = {
  "quit.title": "Quit orch?",
  "quit.confirm": "Quit",
  "quit.and_install": "Quit and install",
  "quit.without_installing": "Quit without installing",
  "quit.update": "orch {version} is ready to install",
  "quit.update_installs": "Quitting installs it. Open orch again to use it.",
  "quit.update_servers": "Terminals and conversations on these servers keep running until you next connect. Then {version} updates orch there, which ends them. orch asks you first.",
  "quit.update_sessions": { one: "{name}: {count} session", other: "{name}: {count} sessions" },
  "quit.files": "Unsaved changes, kept for next time:",
  "quit.files_lost": "These changes could not be kept. Save them first or they will be lost:",
  "quit.chats": "Working right now. Quitting stops the reply; you can continue the conversation next time:",
  "quit.more": { one: "and {count} more", other: "and {count} more" },
};

export const es = {
  "quit.title": "¿Salir de orch?",
  "quit.confirm": "Salir",
  "quit.and_install": "Salir e instalar",
  "quit.without_installing": "Salir sin instalar",
  "quit.update": "orch {version} está lista para instalarse",
  "quit.update_installs": "Al salir se instala. Abre orch de nuevo para usarla.",
  "quit.update_servers": "Las terminales y conversaciones de estos servidores siguen funcionando hasta que vuelvas a conectarte. Entonces {version} actualiza orch ahí, y eso las termina. orch te pregunta antes.",
  "quit.update_sessions": { one: "{name}: {count} sesión", other: "{name}: {count} sesiones" },
  "quit.files": "Cambios sin guardar, se conservan para la próxima vez:",
  "quit.files_lost": "Estos cambios no se pudieron conservar. Guárdalos antes o se van a perder:",
  "quit.chats": "Trabajando ahora mismo. Salir detiene la respuesta; puedes seguir la conversación la próxima vez:",
  "quit.more": { one: "y {count} más", other: "y {count} más" },
} satisfies Shape<typeof en>;

export const pt = {
  "quit.title": "Sair do orch?",
  "quit.confirm": "Sair",
  "quit.and_install": "Sair e instalar",
  "quit.without_installing": "Sair sem instalar",
  "quit.update": "O orch {version} está pronto para instalar",
  "quit.update_installs": "Ao sair, ele é instalado. Abra o orch de novo para usar.",
  "quit.update_servers": "Os terminais e conversas destes servidores continuam até você conectar de novo. Então a {version} atualiza o orch lá, o que os encerra. O orch pergunta antes.",
  "quit.update_sessions": { one: "{name}: {count} sessão", other: "{name}: {count} sessões" },
  "quit.files": "Alterações não salvas, mantidas para a próxima vez:",
  "quit.files_lost": "Estas alterações não puderam ser mantidas. Salve antes ou elas serão perdidas:",
  "quit.chats": "Trabalhando agora. Sair interrompe a resposta; você pode continuar a conversa na próxima vez:",
  "quit.more": { one: "e mais {count}", other: "e mais {count}" },
} satisfies Shape<typeof en>;
