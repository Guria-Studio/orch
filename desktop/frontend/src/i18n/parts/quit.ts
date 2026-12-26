import type { Shape } from "./shape";

// The question before quitting (shell/QuitDialog.tsx). Loaded with it
// (i18n/quit.ts).
export const en = {
  "quit.title": "Quit orch?",
  "quit.confirm": "Quit",
  "quit.files": "Unsaved changes, kept for next time:",
  "quit.files_lost": "These changes could not be kept. Save them first or they will be lost:",
  "quit.chats": "Working right now, quitting stops them:",
  "quit.more": { one: "and {count} more", other: "and {count} more" },
};

export const es = {
  "quit.title": "¿Salir de orch?",
  "quit.confirm": "Salir",
  "quit.files": "Cambios sin guardar, se conservan para la próxima vez:",
  "quit.files_lost": "Estos cambios no se pudieron conservar. Guardalos antes o se van a perder:",
  "quit.chats": "Trabajando ahora mismo, salir los detiene:",
  "quit.more": { one: "y {count} más", other: "y {count} más" },
} satisfies Shape<typeof en>;

export const pt = {
  "quit.title": "Sair do orch?",
  "quit.confirm": "Sair",
  "quit.files": "Alterações não salvas, mantidas para a próxima vez:",
  "quit.files_lost": "Estas alterações não puderam ser mantidas. Salve antes ou elas serão perdidas:",
  "quit.chats": "Trabalhando agora, sair os interrompe:",
  "quit.more": { one: "e mais {count}", other: "e mais {count}" },
} satisfies Shape<typeof en>;
