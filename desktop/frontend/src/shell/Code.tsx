import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { Browser } from "@wailsio/runtime";
import { highlight, MAX_HIGHLIGHT, resolveLink } from "../highlight";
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

type CodeBlock = (code: string, lang: string | null) => ReactNode;
type Reading = { file: string; onOpenFile?: (path: string) => void; codeBlock?: CodeBlock; t: ReturnType<typeof useT> };
const Reader = createContext<Reading>(null as never);

// react-markdown takes these as component types: one that is new on a render
// unmounts every element it drew and draws it again, which drops the person's
// selection (a chat renders on each streamed chunk), a block's "Copied" and its
// Run question. So they are made once, and read what changes from Reader.
const PLUGINS = [remarkGfm];
const COMPONENTS: Components = {
  pre: ({ children }) => <>{children}</>,
  code: function CodeElement({ className, children }) {
    const { codeBlock } = useContext(Reader);
    const text = String(children ?? "");
    const lang = /language-([\w+-]+)/.exec(className ?? "")?.[1] ?? null;
    if (!lang && !text.includes("\n")) {
      return <code className="rounded bg-muted px-1 py-0.5 font-mono text-[0.85em] text-fg">{children}</code>;
    }
    if (codeBlock) return codeBlock(text.replace(/\n$/, ""), lang);
    return (
      <div className="not-prose my-3 overflow-x-auto rounded-lg border border-line bg-[#0d1117] p-3">
        <Code code={text.replace(/\n$/, "")} lang={lang} />
      </div>
    );
  },
  a: function Link({ href, children }) {
    const { file, onOpenFile } = useContext(Reader);
    return (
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
    );
  },
  img: function Image({ alt }) {
    const { t } = useContext(Reader);
    return <span className="text-muted-fg">{alt ? t("shell.md.image_alt", { alt }) : t("shell.md.image")}</span>;
  },
};

// Markdown, as a reader: GitHub's flavour (tables, task lists), no raw HTML
// (an agent's text is untrusted), code blocks highlighted. A web link opens
// in the browser; a relative one opens that file (onOpenFile) when given.
// codeBlock, when given, draws each code block instead (a chat's, with its
// buttons: CodeActions.tsx); elsewhere a block is only its code.
export function Markdown({ text, file = "", onOpenFile, codeBlock }: { text: string; file?: string; onOpenFile?: (path: string) => void; codeBlock?: CodeBlock }) {
  const t = useT();
  return (
    <div className="prose prose-sm prose-invert max-w-none break-words prose-a:wrap-anywhere prose-code:wrap-anywhere prose-pre:bg-transparent prose-pre:p-0 prose-code:before:content-none prose-code:after:content-none prose-a:text-accent-soft">
      <Reader.Provider value={{ file, onOpenFile, codeBlock, t }}>
        <ReactMarkdown remarkPlugins={PLUGINS} components={COMPONENTS}>
          {text}
        </ReactMarkdown>
      </Reader.Provider>
    </div>
  );
}
