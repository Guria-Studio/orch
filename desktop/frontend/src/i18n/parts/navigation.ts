import type { Shape } from "./shape";

// Navigation: quick open (⌘P) and, later, project search (⇧⌘F).
export const en = {
  "nav.quick_open.title": "Quick open",
  "nav.quick_open.placeholder": "Go to file…",
  "nav.quick_open.no_scope": "Open a folder first.",
  "nav.quick_open.scope": "In {name}",
  "nav.quick_open.loading": "Listing files…",
  "nav.quick_open.empty": "No matching files.",
  "nav.quick_open.truncated": "Only part of the folder is listed.",
};

export const es = {
  "nav.quick_open.title": "Apertura rápida",
  "nav.quick_open.placeholder": "Ir al archivo…",
  "nav.quick_open.no_scope": "Abre una carpeta primero.",
  "nav.quick_open.scope": "En {name}",
  "nav.quick_open.loading": "Listando archivos…",
  "nav.quick_open.empty": "Ningún archivo coincide.",
  "nav.quick_open.truncated": "Solo se lista una parte de la carpeta.",
} satisfies Shape<typeof en>;

export const pt = {
  "nav.quick_open.title": "Abertura rápida",
  "nav.quick_open.placeholder": "Ir para o arquivo…",
  "nav.quick_open.no_scope": "Abra uma pasta primeiro.",
  "nav.quick_open.scope": "Em {name}",
  "nav.quick_open.loading": "Listando arquivos…",
  "nav.quick_open.empty": "Nenhum arquivo corresponde.",
  "nav.quick_open.truncated": "Apenas parte da pasta está listada.",
} satisfies Shape<typeof en>;
