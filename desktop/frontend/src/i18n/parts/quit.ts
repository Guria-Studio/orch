import type { Shape } from "./shape";

// The question before quitting (shell/QuitDialog.tsx). Loaded with it
// (i18n/quit.ts).
export const en = {
  "quit.title": "Quit orch?",
  "quit.confirm": "Quit",
  "quit.files": "Unsaved changes, kept for next time:",
  "quit.files_lost": "These changes could not be kept. Save them first or they will be lost:",
  "quit.chats": "Working right now. Quitting stops the reply; you can continue the conversation next time:",
  "quit.more": { one: "and {count} more", other: "and {count} more" },
};

export const es = {
  "quit.title": "¿Salir de orch?",
  "quit.confirm": "Salir",
  "quit.files": "Cambios sin guardar, se conservan para la próxima vez:",
  "quit.files_lost": "Estos cambios no se pudieron conservar. Guardalos antes o se van a perder:",
  "quit.chats": "Trabajando ahora mismo. Salir detiene la respuesta; podés seguir la conversación la próxima vez:",
  "quit.more": { one: "y {count} más", other: "y {count} más" },
} satisfies Shape<typeof en>;

export const pt = {
  "quit.title": "Sair do orch?",
  "quit.confirm": "Sair",
  "quit.files": "Alterações não salvas, mantidas para a próxima vez:",
  "quit.files_lost": "Estas alterações não puderam ser mantidas. Salve antes ou elas serão perdidas:",
  "quit.chats": "Trabalhando agora. Sair interrompe a resposta; você pode continuar a conversa na próxima vez:",
  "quit.more": { one: "e mais {count}", other: "e mais {count}" },
} satisfies Shape<typeof en>;
