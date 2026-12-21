// Only the language table, from shiki/langs: importing it from "shiki" pulled
// shiki's whole runtime (core, textmate, oniguruma, themes) into the main entry
// (F21.1.T1). The runtime loads through loadShiki.
import { bundledLanguagesInfo } from "shiki/langs";
import { onceLoader } from "./chunkLoad";

// shiki's runtime, a chunk of its own: one load shared by the idle prefetch
// (prefetchShiki, from App), the markdown and code highlighters and the diffs.
// A failed load is forgotten, so the next highlight tries again.
export const loadShiki = onceLoader(() => import("shiki"));

// A failed prefetch is left for the first highlight to retry.
export function prefetchShiki() {
  loadShiki().catch(() => {});
}

// Past this a file is shown plain: highlighting a huge file stalls the window.
export const MAX_HIGHLIGHT = 300_000;

const byName: Record<string, string> = {
  dockerfile: "docker",
  makefile: "make",
  gnumakefile: "make",
  "go.mod": "go",
  "go.sum": "go",
  ".gitignore": "shellscript",
  ".env": "dotenv",
};

const ids = new Map<string, string>();
for (const l of bundledLanguagesInfo) {
  ids.set(l.id, l.id);
  for (const a of l.aliases ?? []) ids.set(a, l.id);
}

// The shiki language for a file, by its name or extension; null is plain text.
export function langFor(path: string): string | null {
  const name = path.split("/").pop()!.toLowerCase();
  if (byName[name]) return ids.get(byName[name]) ?? null;
  if (name.startsWith(".env")) return ids.get("dotenv") ?? null;
  const dot = name.lastIndexOf(".");
  if (dot <= 0) return null;
  return ids.get(name.slice(dot + 1)) ?? null;
}

export const isMarkdown = (path: string) => /\.(md|mdx|markdown)$/i.test(path);

// The images the window previews (the Go side's Files.Image takes the same).
export const isImage = (path: string) => /\.(png|jpe?g|gif|webp|ico|svg|bmp)$/i.test(path);
// PDFs come through the same binding, shown by the webview's own viewer.
export const isPDF = (path: string) => /\.pdf$/i.test(path);

// code as shiki's HTML (it escapes the code), loading shiki and the
// language only when first needed.
export async function highlight(code: string, lang: string): Promise<string> {
  const { codeToHtml } = await loadShiki();
  return codeToHtml(code, { lang, theme: "github-dark-default" });
}

export type Link = { kind: "external"; url: string } | { kind: "file"; path: string } | { kind: "none" };

// Where a link in a markdown file leads: the web opens outside the window,
// a relative path opens that file in the same folder tree, an anchor stays.
export function resolveLink(fromFile: string, href: string | undefined): Link {
  if (!href || href.startsWith("#")) return { kind: "none" };
  if (/^(https?:|mailto:)/i.test(href)) return { kind: "external", url: href };
  if (/^[a-z][a-z0-9+.-]*:/i.test(href) || href.startsWith("/")) return { kind: "none" };
  const target = href.split("#")[0].split("?")[0];
  const parts = fromFile.split("/").slice(0, -1);
  for (const seg of target.split("/")) {
    if (seg === "" || seg === ".") continue;
    if (seg === "..") {
      if (!parts.length) return { kind: "none" };
      parts.pop();
    } else parts.push(seg);
  }
  return parts.length ? { kind: "file", path: parts.join("/") } : { kind: "none" };
}
