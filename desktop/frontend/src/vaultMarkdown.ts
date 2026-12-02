// A vault note's markdown: [[wikilinks]], relative .md links and callouts.
//
// Ported from the Onboard NSD site (github.com/Condor-Martech/onboard-nsd,
// used with its owners' permission): src/lib/ui/links.ts and
// src/lib/ui/markdown.ts. Plain remark plugins over the raw mdast, with no
// unist-util-visit; no HTML is ever injected.

/** lowercase, no accents, collapsed spaces. */
export function normalizeText(text: string): string {
  return text
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/\s+/g, " ")
    .trim();
}

export type WikilinkParts = { alvo: string; heading: string | null; texto: string };

/** The inside of `[[...]]`: `target`, `target|alias`, `target#heading`, `target#heading|alias`. */
export function parseWikilink(raw: string): WikilinkParts {
  const [before, ...rest] = raw.replace(/\\\|/g, "|").split("|");
  const alias = rest.join("|").trim();
  const hash = before.indexOf("#");
  const alvo = (hash >= 0 ? before.slice(0, hash) : before).trim().replace(/\.md$/i, "");
  const heading = hash >= 0 ? before.slice(hash + 1).trim() || null : null;
  return { alvo, heading, texto: alias || alvo || heading || "" };
}

/** The wikilink-style target of a relative `.md` link (`../ADRs/ADR-001.md#x`), or null for any other link. */
export function alvoDeLinkMarkdown(href: string): string | null {
  const clean = href.split("#")[0].split("?")[0];
  if (!/\.md$/i.test(clean) || /^[a-z][a-z0-9+.-]*:/i.test(clean)) return null;
  let decoded = clean;
  try {
    decoded = decodeURIComponent(clean);
  } catch {
    // keep the text as it is
  }
  return decoded.replace(/\.md$/i, "");
}

/** The last segment of a note id: its title. */
export const titleOfId = (id: string): string => id.split("/").pop() ?? id;

const segments = (target: string): string[] =>
  target
    .split("/")
    .filter((s) => s !== "" && s !== "." && s !== "..")
    .map(normalizeText);

// Resolves a target against the ids the note links to (the backend already
// resolved them): an id ending with the target's path, else the title equal to
// the target's last segment.
export function resolveTarget(target: string, links: readonly string[]): string | null {
  const segs = segments(target);
  if (segs.length === 0) return null;
  const path = segs.join("/");
  const base = segs[segs.length - 1];
  if (segs.length > 1) {
    const byPath = links.find((id) => {
      const n = id.split("/").map(normalizeText).join("/");
      return n === path || n.endsWith("/" + path);
    });
    if (byPath) return byPath;
  }
  return links.find((id) => normalizeText(titleOfId(id)) === base) ?? null;
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Node = any;

export const WIKI_PREFIX = "wikilink:";
const WIKI_RE = /\[\[([^[\]\n]+?)\]\]/g;

// `[[Note|`code`]]` arrives as three nodes (text, inlineCode, text): joined so
// the wikilink is seen (the alias loses its formatting).
function joinBrokenWikilinks(children: Node[]): void {
  for (let i = 0; i < children.length; i++) {
    const a = children[i];
    if (a.type !== "text" || a.value.lastIndexOf("[[") <= a.value.lastIndexOf("]]")) continue;
    for (let j = i + 1; j < Math.min(children.length, i + 4); j++) {
      const b = children[j];
      if (b.type === "text" && b.value.includes("]]")) {
        const middle = children.slice(i + 1, j).map((n: Node) => n.value ?? "");
        a.value = a.value + middle.join("") + b.value;
        children.splice(i + 1, j - i);
        break;
      }
      if (b.type !== "inlineCode" && b.type !== "text") break;
    }
  }
}

/** Text `[[target|alias]]` becomes a link whose url is `wikilink:<target>`; the reader resolves it. */
export function remarkWikilinks() {
  const visit = (node: Node) => {
    if (!node.children) return;
    joinBrokenWikilinks(node.children);
    const out: Node[] = [];
    for (const child of node.children) {
      if (child.type === "code" || child.type === "inlineCode" || child.type === "link") {
        out.push(child);
        continue;
      }
      if (child.type !== "text") {
        visit(child);
        out.push(child);
        continue;
      }
      const value: string = child.value;
      let last = 0;
      let found = false;
      for (const m of value.matchAll(WIKI_RE)) {
        found = true;
        const at = m.index ?? 0;
        if (at > last) out.push({ type: "text", value: value.slice(last, at) });
        const p = parseWikilink(m[1]);
        out.push({
          type: "link",
          url: WIKI_PREFIX + encodeURIComponent(p.alvo),
          title: null,
          data: { hProperties: { "data-wikilink": "1" } },
          children: [{ type: "text", value: p.texto }],
        });
        last = at + m[0].length;
      }
      if (!found) out.push(child);
      else if (last < value.length) out.push({ type: "text", value: value.slice(last) });
    }
    node.children = out;
  };
  return (tree: Node) => visit(tree);
}

export const CALLOUT_TITLES: Record<string, string> = {
  note: "Note",
  info: "Info",
  tip: "Tip",
  hint: "Tip",
  important: "Important",
  warning: "Warning",
  caution: "Caution",
  danger: "Danger",
  error: "Error",
  bug: "Bug",
  success: "Success",
  check: "Done",
  question: "Question",
  faq: "Question",
  example: "Example",
  quote: "Quote",
  cite: "Quote",
  abstract: "Summary",
  summary: "Summary",
  todo: "To do",
  failure: "Failure",
};

const CALLOUT_RE = /^\[!([A-Za-z-]+)\][+-]?[ \t]*([^\n]*)\n?/;

/** `> [!tip] Title` becomes a blockquote carrying data-callout and data-callout-title. */
export function remarkCallouts() {
  const visit = (node: Node) => {
    if (!node.children) return;
    for (const child of node.children) {
      if (child.type === "blockquote") {
        const p = child.children?.[0];
        const t = p?.type === "paragraph" ? p.children?.[0] : null;
        if (t?.type === "text") {
          const m = CALLOUT_RE.exec(t.value);
          if (m) {
            const kind = m[1].toLowerCase();
            const title = m[2].trim() || CALLOUT_TITLES[kind] || kind[0].toUpperCase() + kind.slice(1);
            t.value = t.value.slice(m[0].length);
            if (t.value === "") p.children.shift();
            if (p.children.length === 0) child.children.shift();
            child.data = { ...(child.data ?? {}), hProperties: { "data-callout": kind, "data-callout-title": title } };
          }
        }
      }
      visit(child);
    }
  };
  return (tree: Node) => visit(tree);
}

const alnum = (t: string) => normalizeText(t).replace(/[^a-z0-9]/g, "");

/** Drops the body's first `# Heading` when it repeats the note's title (the header shows it). */
export function removeLeadingH1(content: string, title: string): string {
  const m = /^\s*#\s+(.+?)\s*(?:\n|$)/.exec(content);
  if (!m || alnum(m[1]) !== alnum(title)) return content;
  return content.slice(m[0].length).replace(/^\s*\n/, "");
}
