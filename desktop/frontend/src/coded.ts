import { placeText } from "./hosts";
import { fromCode, hasKey, t, type MessageKey, type Vars } from "./i18n";

// The page's half of desktop/coded.go: a reason the Go side sends as English
// text with a stable code beside it, shown in the current language when the
// dictionary has `code.<code>`, else as the Go side's own text.

/** The params a coded reason embeds, as the bindings type them. */
export type CodeParams = { [name: string]: string | undefined } | null | undefined;

const varsOf = (params: CodeParams): Vars => {
  const out: Vars = {};
  for (const [k, v] of Object.entries(params ?? {})) if (typeof v === "string") out[k] = v;
  // A server's state is a word of the Go side's, not of the person's language.
  const state = `remote.servers.state.${out.state}`;
  if (out.state && hasKey(state)) out.state = t(state as MessageKey).toLowerCase();
  return out;
};

/** A struct field's reason (Share.error, GitCommitResult.error…) by its sibling code and params. */
export function codedText(code: string | null | undefined, params: CodeParams, fallback: string): string {
  return fromCode(code, fallback, varsOf(params));
}

/**
 * A thrown binding error's text. Wails sends a *Coded error as a RuntimeError
 * whose message is the English sentence and whose cause is {code, params};
 * anything else is shown as its message. `say` may reword params first (a git
 * status word, say) before they go into the translated sentence.
 */
export function errorText(err: unknown, say?: (params: CodeParams) => CodeParams): string {
  const message = String((err as Error | null)?.message ?? err);
  const c = causeOf(err);
  return placeText(c ? codedText(c.code, say ? say(c.params) : c.params, message) : message);
}

/** A thrown binding error's code and params (its Wails cause), or null when it has none. */
export function causeOf(err: unknown): { code: string; params: CodeParams } | null {
  const cause = (err as { cause?: unknown } | null)?.cause;
  if (!cause || typeof cause !== "object") return null;
  const { code, params } = cause as { code?: unknown; params?: unknown };
  if (typeof code !== "string" || !code) return null;
  return { code, params: params && typeof params === "object" ? (params as CodeParams) : null };
}
