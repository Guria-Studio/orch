import type { Shape } from "./shape";

// The state of a tab whose folder is no longer added to orch, or was not found
// (shell/MissingFolder.tsx, #980). Loaded with it (i18n/missing.ts).
export const en = {
  "missing.title": "This folder is no longer added to orch",
  "missing.hint": "Its files were not touched. Add it again to keep working here.",
  "missing.not_found": "This folder was not found",
  "missing.not_found_hint": "It is still in your list. If it is on an external drive, connect it. Then try again.",
  "missing.add": "Add it again",
  "missing.adding": "Adding…",
  "missing.unopened": "orch could not open this folder. Check that it still exists.",
  "missing.connect_hint": "It is on {server}, which is not connected. Connect it first, then add the folder again.",
  "missing.server_gone": "Its server is no longer added either. Add the server first, then add the folder from it.",
  "missing.open_servers": "Go to Servers",
  "missing.draft": "Your unsaved changes to {name} are kept while this tab is open",
};

export const es = {
  "missing.title": "Esta carpeta ya no está agregada a orch",
  "missing.hint": "Sus archivos no se tocaron. Agrégala de nuevo para seguir trabajando aquí.",
  "missing.not_found": "No se encontró esta carpeta",
  "missing.not_found_hint": "Sigue en tu lista. Si está en un disco externo, conéctalo. Después reintenta.",
  "missing.add": "Agregarla de nuevo",
  "missing.adding": "Agregando…",
  "missing.unopened": "orch no pudo abrir esta carpeta. Comprueba que todavía exista.",
  "missing.connect_hint": "Está en {server}, que no está conectado. Conéctalo primero y luego agrega la carpeta de nuevo.",
  "missing.server_gone": "Su servidor tampoco está agregado ya. Agrega primero el servidor y luego agrega la carpeta desde él.",
  "missing.open_servers": "Ir a Servidores",
  "missing.draft": "Tus cambios sin guardar en {name} se conservan mientras esta pestaña esté abierta",
} satisfies Shape<typeof en>;

export const pt = {
  "missing.title": "Esta pasta não está mais adicionada ao orch",
  "missing.hint": "Os arquivos dela não foram alterados. Adicione-a de novo para continuar trabalhando aqui.",
  "missing.not_found": "Esta pasta não foi encontrada",
  "missing.not_found_hint": "Ela ainda está na sua lista. Se estiver em um disco externo, conecte-o. Depois tente de novo.",
  "missing.add": "Adicionar de novo",
  "missing.adding": "Adicionando…",
  "missing.unopened": "O orch não conseguiu abrir esta pasta. Verifique se ela ainda existe.",
  "missing.connect_hint": "Ela está em {server}, que não está conectado. Conecte-o primeiro e depois adicione a pasta de novo.",
  "missing.server_gone": "O servidor dela também não está mais adicionado. Adicione primeiro o servidor e depois adicione a pasta a partir dele.",
  "missing.open_servers": "Ir para Servidores",
  "missing.draft": "Suas alterações não salvas em {name} são mantidas enquanto esta aba estiver aberta",
} satisfies Shape<typeof en>;
