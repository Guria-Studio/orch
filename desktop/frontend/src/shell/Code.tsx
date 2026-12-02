import { useEffect, useState } from "react";
import ReactMarkdown, { defaultUrlTransform } from "react-markdown";
import remarkGfm from "remark-gfm";
import { Browser } from "@wailsio/runtime";
import { highlight, MAX_HIGHLIGHT, resolveLink } from "../highlight";
import { remarkWikilinks, WIKI_PREFIX } from "../vaultMarkdown";
import { useVaultConfigured } from "../vaultStatus";
import { CitationChip } from "./CitationChip";
import { useT } from "../i18n";

// Code, highlighted by shiki once it has loaded (plain until then, and for
// anything too big or in no known language). Shiki escapes the code, so its
// HTML is safe to insert.
export function Code({ code, lang, numbered }: { code: string; lang: string | null; numbered?: boolean }) {
  const [html, setHtml] = useState("");
  useEffect(() => {
    setHtml("");
    if (!lang || code.length > MAX_HIGHLIGHT) return;
    let live = true;
    highlight(code, lang).then(
      (h) => live && setHtml(h),
      () => {}, // an unknown grammar stays plain
    );
    return () => {
      live = false;
    };
  }, [code, lang]);

  const cls = `code font-mono text-xs leading-5 ${numbered ? "numbered" : ""}`;
  if (html) return <div className={cls} dangerouslySetInnerHTML={{ __html: html }} />;
  return (
    <div className={cls}>
      <pre className="shiki">
        <code>
          {code.split("\n").map((l, i) => (
            <span key={i} className="line">
              {l}
              {"\n"}
            </span>
          ))}
        </code>
      </pre>
    </div>
  );
}

// Markdown, as a reader: GitHub's flavour (tables, task lists), no raw HTML
// (an agent's text is untrusted), code blocks highlighted. A web link opens
// in the browser; a relative one opens that file (onOpenFile) when given.
// cites: [[Title]] becomes a chip that opens that note in the vault tab, only
// when a vault is set up (an agent's message, not a file).
export function Markdown({ text, file = "", onOpenFile, cites }: { text: string; file?: string; onOpenFile?: (path: string) => void; cites?: boolean }) {
  const t = useT();
  const vault = useVaultConfigured();
  const cite = !!cites && vault;
  return (
    <div className="prose prose-sm prose-invert max-w-none prose-pre:bg-transparent prose-pre:p-0 prose-code:before:content-none prose-code:after:content-none prose-a:text-accent-soft">
      <ReactMarkdown
        remarkPlugins={cite ? [remarkGfm, remarkWikilinks] : [remarkGfm]}
        urlTransform={cite ? (url) => (url.startsWith(WIKI_PREFIX) ? url : defaultUrlTransform(url)) : undefined}
        components={{
          pre: ({ children }) => <>{children}</>,
          code: ({ className, children }) => {
            const text = String(children ?? "");
            const lang = /language-([\w+-]+)/.exec(className ?? "")?.[1] ?? null;
            if (!lang && !text.includes("\n")) {
              return <code className="rounded bg-muted px-1 py-0.5 font-mono text-[0.85em] text-fg">{children}</code>;
            }
            return (
              <div className="not-prose my-3 overflow-x-auto rounded-lg border border-line bg-[#0d1117] p-3">
                <Code code={text.replace(/\n$/, "")} lang={lang} />
              </div>
            );
          },
          a: ({ href, children }) =>
            cite && href?.startsWith(WIKI_PREFIX) ? (
              <CitationChip title={decodeURIComponent(href.slice(WIKI_PREFIX.length))}>{children}</CitationChip>
            ) : (
            <a
              href={href}
              onClick={(e) => {
                e.preventDefault();
                const link = resolveLink(file, href);
                if (link.kind === "external") void Browser.OpenURL(link.url);
                else if (link.kind === "file" && onOpenFile) onOpenFile(link.path);
              }}
              className="cursor-pointer"
            >
              {children}
            </a>
            ),
          img: ({ alt }) => <span className="text-muted-fg">{alt ? t("shell.md.image_alt", { alt }) : t("shell.md.image")}</span>,
        }}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}
