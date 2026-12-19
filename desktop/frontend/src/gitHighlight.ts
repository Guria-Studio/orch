import type { ThemedToken } from "shiki";
import { loadShiki, MAX_HIGHLIGHT } from "./highlight";

// One side of a diff as shiki tokens per line, or null when it is too big or
// the language is unknown (the diff then shows plain text). shiki is loaded
// the first time a diff needs it.
export async function tokenLines(code: string, lang: string | null): Promise<ThemedToken[][] | null> {
  if (!lang || !code || code.length > MAX_HIGHLIGHT) return null;
  try {
    const { codeToTokensBase } = await loadShiki();
    return await codeToTokensBase(code, { lang: lang as never, theme: "github-dark-default" });
  } catch {
    return null; // an unknown grammar stays plain
  }
}
