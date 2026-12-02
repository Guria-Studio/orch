import { useEffect, useState } from "react";
import { ChevronRight, File, Folder, FolderOpen, LoaderCircle, Search, X } from "lucide-react";
import { Files } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Entry, FileContent } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { isImage, isMarkdown, isPDF, langFor } from "../highlight";
import { Code, Markdown } from "./Code";

const errorText = (err: unknown) => String((err as Error)?.message ?? err);

// A folder's tree, each level read when it is opened, under a box that finds
// files by name anywhere below (the Go side walks the folder).
export function FileTree({ root, selected, onOpen }: { root: string; selected: string; onOpen: (path: string) => void }) {
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<Entry[] | null>(null);
  const q = query.trim();
  useEffect(() => {
    setFound(null);
    if (!q) return;
    let cancelled = false;
    const timer = window.setTimeout(() => {
      Files.Find(root, q).then(
        (e) => !cancelled && setFound(e ?? []),
        () => !cancelled && setFound([]),
      );
    }, 150);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [root, q]);
  useEffect(() => setQuery(""), [root]);

  return (
    <div className="text-[13px]">
      <div className="sticky top-0 z-10 bg-card px-2 pt-1 pb-1.5">
        <label className="flex h-7 items-center gap-1.5 rounded-md border border-line-strong bg-bg px-2 focus-within:border-accent/60">
          <Search className="size-3.5 shrink-0 text-muted-fg" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") setQuery("");
              if (e.key === "Enter" && found?.[0]) onOpen(found[0].path);
            }}
            placeholder="Find files"
            aria-label="Find files"
            className="min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-muted-fg/70"
          />
          {query && (
            <button type="button" aria-label="Clear" onClick={() => setQuery("")} className="text-muted-fg hover:text-fg">
              <X className="size-3" />
            </button>
          )}
        </label>
      </div>
      {!q ? (
        <div className="pb-1">
          <Level root={root} rel="" depth={0} selected={selected} onOpen={onOpen} />
        </div>
      ) : found === null ? (
        <div className="px-3 py-1">
          <LoaderCircle className="size-3 animate-spin text-muted-fg" />
        </div>
      ) : found.length === 0 ? (
        <div className="px-3 py-2 text-xs text-muted-fg">No file matches “{q}”</div>
      ) : (
        <ul className="pb-1">
          {found.map((e) => {
            const dir = e.path.slice(0, e.path.length - e.name.length).replace(/\/$/, "");
            return (
              <li key={e.path}>
                <button
                  type="button"
                  onClick={() => onOpen(e.path)}
                  title={e.path}
                  className={`flex h-6 w-full items-center gap-1.5 px-2 text-left ${selected === e.path ? "bg-sidebar-accent text-fg" : "text-fg/80 hover:bg-white/5"}`}
                >
                  <File className="size-3.5 shrink-0 text-muted-fg" strokeWidth={1.75} />
                  <span className="shrink-0">
                    <Highlight text={e.name} q={q} />
                  </span>
                  {dir && <span className="min-w-0 truncate text-2xs text-muted-fg/70">{dir}</span>}
                </button>
              </li>
            );
          })}
          {found.length >= 200 && <li className="px-3 py-1 text-2xs text-muted-fg">First 200 matches; type more to narrow.</li>}
        </ul>
      )}
    </div>
  );
}

// The name with the part that matched in the accent.
function Highlight({ text, q }: { text: string; q: string }) {
  const i = text.toLowerCase().indexOf(q.toLowerCase());
  if (i < 0) return <>{text}</>;
  return (
    <>
      {text.slice(0, i)}
      <span className="text-accent-soft">{text.slice(i, i + q.length)}</span>
      {text.slice(i + q.length)}
    </>
  );
}

function Level({ root, rel, depth, selected, onOpen }: { root: string; rel: string; depth: number; selected: string; onOpen: (path: string) => void }) {
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    setEntries(null);
    Files.List(root, rel).then((e) => setEntries(e ?? []), (err) => setError(errorText(err)));
  }, [root, rel]);
  const pad = { paddingLeft: 8 + depth * 12 };
  if (error) return <div className="truncate py-1 text-2xs text-red-400" style={pad} title={error}>{error}</div>;
  if (!entries) return <div className="py-1" style={pad}><LoaderCircle className="size-3 animate-spin text-muted-fg" /></div>;
  if (!entries.length && depth === 0) return <div className="px-3 py-2 text-xs text-muted-fg">Empty folder</div>;
  return (
    <>
      {entries.map((e) => (e.dir ? <Dir key={e.path} entry={e} root={root} depth={depth} selected={selected} onOpen={onOpen} /> : (
        <button
          key={e.path}
          type="button"
          onClick={() => onOpen(e.path)}
          title={e.path}
          className={`flex h-6 w-full items-center gap-1.5 pr-2 text-left ${selected === e.path ? "bg-sidebar-accent text-fg" : "text-fg/80 hover:bg-white/5"}`}
          style={{ paddingLeft: 8 + depth * 12 + 14 }}
        >
          <File className="size-3.5 shrink-0 text-muted-fg" strokeWidth={1.75} />
          <span className="truncate">{e.name}</span>
        </button>
      )))}
    </>
  );
}

function Dir({ entry, root, depth, selected, onOpen }: { entry: Entry; root: string; depth: number; selected: string; onOpen: (path: string) => void }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(!open)}
        className="flex h-6 w-full items-center gap-1 pr-2 text-left text-fg/85 hover:bg-white/5"
        style={{ paddingLeft: 8 + depth * 12 }}
      >
        <ChevronRight className={`size-3 shrink-0 text-muted-fg transition-transform ${open ? "rotate-90" : ""}`} />
        {open ? <FolderOpen className="size-3.5 shrink-0 text-accent-soft" strokeWidth={1.75} /> : <Folder className="size-3.5 shrink-0 text-accent-soft" strokeWidth={1.75} />}
        <span className="truncate">{entry.name}</span>
      </button>
      {open && <Level root={root} rel={entry.path} depth={depth + 1} selected={selected} onOpen={onOpen} />}
    </>
  );
}

// A file, read-only: markdown as a reader (or its source), code highlighted
// with line numbers.
export function FileView({ root, path, onOpenFile }: { root: string; path: string; onOpenFile: (path: string) => void }) {
  if (isImage(path)) return <ImageView root={root} path={path} />;
  if (isPDF(path)) return <PDFView root={root} path={path} />;
  return <TextView root={root} path={path} onOpenFile={onOpenFile} />;
}

// A PDF in the webview's own viewer (WebKit's: pages, zoom, text selection).
// ponytail: the data URL becomes a blob URL, which WebKit frames where it may
// refuse a data: one; pdf.js only if a platform's webview cannot show PDFs.
function PDFView({ root, path }: { root: string; path: string }) {
  const [url, setURL] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    let blobURL = "";
    let cancelled = false;
    setURL("");
    setError("");
    Files.Image(root, path)
      .then((data) => fetch(data))
      .then((res) => res.blob())
      .then((blob) => {
        if (cancelled) return;
        blobURL = URL.createObjectURL(new Blob([blob], { type: "application/pdf" }));
        setURL(blobURL);
      })
      .catch((err) => !cancelled && setError(errorText(err)));
    return () => {
      cancelled = true;
      if (blobURL) URL.revokeObjectURL(blobURL);
    };
  }, [root, path]);
  if (error) return <div className="p-6 text-sm text-red-400 select-text">{error}</div>;
  if (!url) return <div className="p-6"><LoaderCircle className="size-4 animate-spin text-muted-fg" /></div>;
  return <iframe src={url} title={path} className="size-full border-0 bg-[#525659]" />;
}

// An image on a checkerboard (so transparency shows), fit to the pane;
// click for its actual size. An SVG is an <img> too: its scripts never run.
function ImageView({ root, path }: { root: string; path: string }) {
  const [src, setSrc] = useState("");
  const [error, setError] = useState("");
  const [size, setSize] = useState<{ w: number; h: number } | null>(null);
  const [actual, setActual] = useState(false);
  useEffect(() => {
    setSrc("");
    setError("");
    setSize(null);
    Files.Image(root, path).then(setSrc, (err) => setError(errorText(err)));
  }, [root, path]);
  if (error) return <div className="p-6 text-sm text-red-400 select-text">{error}</div>;
  if (!src) return <div className="p-6"><LoaderCircle className="size-4 animate-spin text-muted-fg" /></div>;
  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 items-center gap-3 border-b border-line px-4 py-1.5 text-2xs text-muted-fg">
        {size && <span className="tabular-nums">{size.w} × {size.h}</span>}
        <button type="button" onClick={() => setActual(!actual)} className="ml-auto hover:text-fg">
          {actual ? "Fit" : "Actual size"}
        </button>
      </div>
      <div
        className={`min-h-0 flex-1 overflow-auto p-6 ${actual ? "" : "flex items-center justify-center"}`}
        style={{ backgroundImage: "repeating-conic-gradient(#1a1a1a 0% 25%, #121212 0% 50%)", backgroundSize: "16px 16px" }}
      >
        <img
          src={src}
          alt={path}
          onLoad={(e) => setSize({ w: e.currentTarget.naturalWidth, h: e.currentTarget.naturalHeight })}
          onClick={() => setActual(!actual)}
          className={actual ? "max-w-none cursor-zoom-out" : "max-h-full max-w-full cursor-zoom-in object-contain"}
          style={{ imageRendering: size && size.w <= 64 ? "pixelated" : "auto", minWidth: size && size.w <= 64 && !actual ? 128 : undefined }}
        />
      </div>
    </div>
  );
}

function TextView({ root, path, onOpenFile }: { root: string; path: string; onOpenFile: (path: string) => void }) {
  const [file, setFile] = useState<FileContent | null>(null);
  const [error, setError] = useState("");
  const [source, setSource] = useState(false);
  useEffect(() => {
    setFile(null);
    setError("");
    setSource(false);
    Files.Read(root, path).then(setFile, (err) => setError(errorText(err)));
  }, [root, path]);
  if (error) return <div className="p-6 text-sm text-red-400 select-text">{error}</div>;
  if (!file) return <div className="p-6"><LoaderCircle className="size-4 animate-spin text-muted-fg" /></div>;
  if (file.binary) return <div className="p-6 text-sm text-muted-fg">Binary file ({file.size.toLocaleString()} bytes) — not shown.</div>;
  const md = isMarkdown(path);
  return (
    <div className="relative h-full overflow-auto select-text">
      {md && (
        <div className="sticky top-0 z-10 flex justify-end px-4 pt-3">
          <div className="flex rounded-md border border-line-strong bg-card p-0.5 text-2xs">
            {(["Preview", "Source"] as const).map((label) => (
              <button
                key={label}
                type="button"
                onClick={() => setSource(label === "Source")}
                className={`rounded px-2 py-0.5 ${source === (label === "Source") ? "bg-muted text-fg" : "text-muted-fg hover:text-fg"}`}
              >
                {label}
              </button>
            ))}
          </div>
        </div>
      )}
      {md && !source ? (
        <div className="mx-auto max-w-3xl px-8 pb-10">
          <Markdown text={file.text} file={path} onOpenFile={onOpenFile} />
        </div>
      ) : (
        <div className="py-3 pr-6">
          <Code code={file.text.replace(/\n$/, "")} lang={md ? "markdown" : langFor(path)} numbered />
        </div>
      )}
      {file.truncated && <div className="px-4 py-2 text-xs text-muted-fg">Only the first megabyte of {file.size.toLocaleString()} bytes is shown.</div>}
    </div>
  );
}
