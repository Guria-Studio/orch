import { createContext, useContext, useEffect, useRef, useState, type FormEvent, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from "react";
import { Check, ChevronRight, FolderOpen, FolderPlus, GitBranch, LoaderCircle, Monitor, Plus } from "lucide-react";
import { Projects, Servers as ServersApi } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { cloneName, defaultParent, resolveTarget, savedTarget, saveParent, saveTarget, targetTone, validCloneURL, validParent, validRepoName, type AddChoice, type Target, type TargetTone } from "../addProject";
import { causeOf, errorText } from "../coded";
import { useT } from "../i18n";
import type { ServerInfo } from "../servers";
import { toastError } from "../toasts";
import { useModal } from "./useModal";
import { RemoteFolderPicker } from "./RemoteFolderPicker";

// The "Add project" menu, after Orca's: a title with the target it adds to
// (this Mac, or a saved server, remembered for next time), then Browse folder
// (the default, ↵), Clone from URL and Create new project. The window owns
// what a choice opens (App.tsx): the native picker, the remote folder picker,
// or the dialogs below. The menu reaches the window through AddProjectContext,
// so the sidebar, the landing and Settings > Folders draw the same one.
//
// An offline server can be chosen: choosing it starts its connection, and the
// actions wait, disabled, until it is connected (the status line says so and
// offers Connect again when it failed). That keeps the choice in one place
// instead of refusing it and sending the person to Settings first.

export type AddProjectCtx = {
  servers: readonly ServerInfo[];
  onPick: (c: AddChoice) => void;
  /** > 0 when ⌘O asked for the menu; onOpened sets it back once a listening menu opened. */
  request: number;
  onOpened: () => void;
  /** Bumped after each project added, for lists that read the folders themselves. */
  added: number;
};

export const AddProjectContext = createContext<AddProjectCtx>({ servers: [], onPick: () => {}, request: 0, onOpened: () => {}, added: 0 });

const DOT: Record<TargetTone, string> = { local: "", online: "bg-emerald-500", connecting: "animate-pulse bg-amber-500", offline: "bg-neutral-500/60" };
const serverName = (s: ServerInfo | undefined, id: string) => (s ? s.name || s.target : id);

function Dot({ tone }: { tone: TargetTone }) {
  return tone === "local" ? <Monitor className="size-3.5 shrink-0 text-muted-fg" strokeWidth={1.75} /> : <span aria-hidden className={`size-1.5 shrink-0 rounded-full ${DOT[tone]}`} />;
}

const MENU_W = 288;

// The trigger and its dropdown. variant "icon" is the sidebar's "+"; "button"
// the landing's and Settings' full button. listen: ⌘O opens this one.
export function AddProjectMenu({ variant = "icon", listen = false }: { variant?: "icon" | "button"; listen?: boolean }) {
  const t = useT();
  const ctx = useContext(AddProjectContext);
  const { servers } = ctx;
  const [open, setOpen] = useState(false);
  const [sub, setSub] = useState(false);
  const [saved, setSaved] = useState<Target>(savedTarget);
  const [at, setAt] = useState({ top: 0, left: 0 });
  const trigger = useRef<HTMLButtonElement>(null);
  const box = useRef<HTMLDivElement>(null);
  const menu = useRef<HTMLDivElement>(null);

  const target = resolveTarget(saved, servers);
  const server = servers.find((s) => s.id === target);
  const tone = targetTone(target, servers);
  const ready = tone === "local" || tone === "online";
  const label = target ? serverName(server, target) : t("addproject.this_mac");

  const show = () => {
    const r = trigger.current?.getBoundingClientRect();
    if (r) setAt({ top: r.bottom + 4, left: Math.max(4, Math.min(r.left, window.innerWidth - MENU_W - 8)) });
    setSaved(savedTarget()); // another menu (the landing's, Settings') may have changed it
    setSub(false);
    setOpen(true);
  };

  // ⌘O, from the window.
  useEffect(() => {
    if (!listen || ctx.request <= 0) return;
    show();
    ctx.onOpened();
  }, [listen, ctx.request]);

  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false);
    window.addEventListener("mousedown", away);
    return () => window.removeEventListener("mousedown", away);
  }, [open]);

  // Browse is the default: focused when the menu opens, so ↵ runs it.
  useEffect(() => {
    if (open) menu.current?.querySelector<HTMLButtonElement>('[data-default="true"]:not(:disabled)')?.focus();
  }, [open, ready]);

  const choose = (id: Target) => {
    setSaved(id);
    saveTarget(id);
    setSub(false);
    if (id && targetTone(id, servers) === "offline") void ServersApi.Connect(id).catch((e) => toastError(e));
  };
  const pick = (action: AddChoice["action"]) => {
    setOpen(false);
    ctx.onPick({ action, target });
  };

  // Arrows move between the entries that can be chosen; Esc closes the
  // target list first, then the menu.
  const onKey = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    if (e.key === "Escape") {
      e.stopPropagation();
      if (sub) setSub(false);
      else {
        setOpen(false);
        trigger.current?.focus();
      }
      return;
    }
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    const items = [...(menu.current?.querySelectorAll<HTMLButtonElement>('[role^="menuitem"]:not(:disabled)') ?? [])];
    if (!items.length) return;
    const i = items.indexOf(document.activeElement as HTMLButtonElement);
    const next = e.key === "ArrowDown" ? (i + 1) % items.length : (i <= 0 ? items.length : i) - 1;
    items[next].focus();
  };

  const side = at.left + MENU_W + 240 < window.innerWidth ? "left-full ml-1" : "right-full mr-1";
  const row = "flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-[13px] text-fg/90 hover:bg-white/10 focus:bg-white/10 focus:outline-none disabled:opacity-40 disabled:hover:bg-transparent";

  return (
    <div ref={box} className={variant === "icon" ? "relative shrink-0" : "relative"}>
      {variant === "icon" ? (
        <button
          ref={trigger}
          type="button"
          aria-label={t("shell.sidebar.add_project")}
          title={t("shell.sidebar.add_project")}
          aria-haspopup="menu"
          aria-expanded={open}
          onClick={() => (open ? setOpen(false) : show())}
          className="flex size-7 items-center justify-center rounded-md text-muted-fg hover:bg-white/8 hover:text-fg"
        >
          <Plus className="size-4" strokeWidth={1.75} />
        </button>
      ) : (
        <button
          ref={trigger}
          type="button"
          aria-haspopup="menu"
          aria-expanded={open}
          onClick={() => (open ? setOpen(false) : show())}
          className="inline-flex w-full items-center justify-center gap-1.5 rounded-md border border-line-strong bg-muted/70 px-4 py-2 text-sm font-medium hover:bg-hover"
        >
          <FolderPlus className="size-3.5" /> {t("addproject.title")}…
        </button>
      )}
      {open && (
        <div ref={menu} role="menu" aria-label={t("addproject.title")} onKeyDown={onKey} style={{ top: at.top, left: at.left, width: MENU_W }} className="fixed z-50 rounded-lg border border-line-strong bg-sidebar p-1 shadow-xl shadow-black/50">
          <div className="relative flex items-center gap-2 px-2 py-1">
            <span className="text-xs font-semibold text-muted-fg">{t("addproject.title")}</span>
            <button
              type="button"
              role="menuitem"
              aria-haspopup="menu"
              aria-expanded={sub}
              aria-label={t("addproject.target", { target: label })}
              onClick={() => setSub((v) => !v)}
              onKeyDown={(e) => e.key === "ArrowRight" && (e.preventDefault(), setSub(true))}
              className="ml-auto flex min-w-0 items-center gap-1.5 rounded px-1.5 py-0.5 text-xs text-fg/80 hover:bg-white/10 focus:bg-white/10 focus:outline-none"
            >
              <Dot tone={tone} />
              <span className="truncate">{label}</span>
              <ChevronRight className="size-3 shrink-0 text-muted-fg" />
            </button>
            {sub && (
              <div role="menu" aria-label={t("addproject.targets")} className={`absolute top-0 ${side} w-56 rounded-lg border border-line-strong bg-sidebar p-1 shadow-xl shadow-black/50`}>
                <TargetItem label={t("addproject.this_mac")} tone="local" checked={target === ""} onChoose={() => choose("")} />
                {servers.map((s) => {
                  const tn = targetTone(s.id, servers);
                  return (
                    <TargetItem
                      key={s.id}
                      label={serverName(s, s.id)}
                      tone={tn}
                      status={t(`remote.servers.state.${s.state || "offline"}` as never)}
                      checked={target === s.id}
                      onChoose={() => choose(s.id)}
                    />
                  );
                })}
              </div>
            )}
          </div>
          {!ready && server && (
            <div role="status" className="mx-2 mb-1 flex items-center gap-2 rounded bg-white/5 px-2 py-1.5 text-2xs text-muted-fg">
              <span className="flex-1">{t(tone === "connecting" ? "addproject.connecting" : "addproject.offline", { server: label })}</span>
              {tone === "offline" && (
                <button type="button" onClick={() => void ServersApi.Connect(target).catch((e) => toastError(e))} className="shrink-0 rounded px-1 font-medium text-accent-soft hover:bg-white/8">
                  {t("addproject.connect")}
                </button>
              )}
            </div>
          )}
          <div className="border-t border-line pt-1">
            <button type="button" role="menuitem" data-default="true" aria-keyshortcuts="Enter" disabled={!ready} onClick={() => pick("browse")} className={row}>
              <FolderOpen className="size-4 shrink-0 text-muted-fg" strokeWidth={1.75} />
              <span className="flex-1">{t("addproject.browse")}</span>
              <kbd aria-hidden className="text-2xs text-muted-fg">↵</kbd>
            </button>
            <button type="button" role="menuitem" disabled={!ready} onClick={() => pick("clone")} className={row}>
              <GitBranch className="size-4 shrink-0 text-muted-fg" strokeWidth={1.75} />
              <span className="flex-1">{t("addproject.clone")}</span>
            </button>
            <button type="button" role="menuitem" disabled={!ready} onClick={() => pick("create")} className={row}>
              <Plus className="size-4 shrink-0 text-muted-fg" strokeWidth={1.75} />
              <span className="flex-1">{t("addproject.create")}</span>
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

function TargetItem({ label, tone, status, checked, onChoose }: { label: string; tone: TargetTone; status?: string; checked: boolean; onChoose: () => void }) {
  return (
    <button
      type="button"
      role="menuitemradio"
      aria-checked={checked}
      title={status}
      onClick={onChoose}
      className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-[13px] text-fg/90 hover:bg-white/10 focus:bg-white/10 focus:outline-none"
    >
      <Dot tone={tone} />
      <span className="flex-1 truncate">{label}</span>
      {status && <span className="sr-only">{status}</span>}
      {checked && <Check className="size-3.5 shrink-0 text-accent-soft" />}
    </button>
  );
}

// ---- the dialogs ----

type Field = "url" | "parent" | "name";

// The Go side's refusals that are about one field: said under it, to correct
// it. Anything else (git.clone_auth, git.clone_failed, remote.offline…) is a
// toast.
const FIELD_OF: Record<string, Field> = {
  "git.bad_url": "url",
  "project.bad_parent": "parent",
  "project.bad_name": "name",
  "project.name_needed": "name",
  "project.exists": "name",
};

type Pending = { cancel?: () => void };

export type RepoDone = { root: string; name: string; init: boolean };

// Clone from URL (mode "clone") or Create new project (mode "create") on
// target. The fields are checked as the Go side checks them, under each
// field once it was left or the form sent; the Go side's answer decides. A
// clone shows busy until git is done; Cancel then stops it (the binding's
// promise is cancelled, which cancels the Go call's context: git is killed
// and what it wrote removed) and the form comes back.
export function RepoDialog({ mode, target, servers, onClose, onDone }: { mode: "clone" | "create"; target: Target; servers: readonly ServerInfo[]; onClose: () => void; onDone: (r: RepoDone) => void }) {
  const t = useT();
  const server = servers.find((s) => s.id === target);
  const where = target ? serverName(server, target) : t("addproject.this_mac");
  const [url, setUrl] = useState("");
  const [name, setName] = useState("");
  const [nameEdited, setNameEdited] = useState(mode === "create");
  const [parent, setParent] = useState(() => defaultParent(target, servers));
  const [init, setInit] = useState(true);
  const [left, setLeft] = useState<Record<Field, boolean>>({ url: false, parent: false, name: false });
  const [sent, setSent] = useState(false);
  const [refused, setRefused] = useState<Partial<Record<Field, string>>>({});
  const [busy, setBusy] = useState(false);
  const [picking, setPicking] = useState(false);
  const pending = useRef<Pending | null>(null);
  const cancelled = useRef(false);

  const finalName = nameEdited ? name : cloneName(url.trim());
  const value: Record<Field, string> = { url: url.trim(), parent, name: finalName };
  const urlProblem = mode !== "clone" ? "" : !value.url ? t("addproject.clone.url_needed") : !validCloneURL(value.url) ? t("addproject.clone.url_invalid") : "";
  const problem: Record<Field, string> = {
    url: urlProblem,
    parent: !parent ? t("addproject.parent_needed") : !validParent(parent) ? t("addproject.parent_invalid") : "",
    // No name to take from a bad URL: the URL's own message says enough.
    name: !finalName ? (urlProblem && !nameEdited ? "" : t("addproject.name_needed")) : !validRepoName(finalName) ? t("addproject.name_invalid") : "",
  };
  // A field speaks once left with something in it, or once the form was sent;
  // what the Go side refused stays until the field changes.
  const errorOf = (f: Field) => refused[f] || (sent || (left[f] && value[f] !== "") ? problem[f] : "");

  const edit = (f: Field, apply: () => void) => {
    apply();
    setRefused((r) => ({ ...r, [f]: undefined }));
  };

  const submit = async (e?: FormEvent) => {
    e?.preventDefault();
    if (busy) return;
    setSent(true);
    if (problem.url || problem.parent || problem.name) return;
    setRefused({});
    setBusy(true);
    cancelled.current = false;
    saveParent(target, parent);
    try {
      const call = mode === "clone" ? Projects.Clone(target, parent, finalName, url.trim()) : Projects.CreateNew(target, parent, finalName);
      pending.current = call as Pending;
      const root = await call;
      pending.current = null;
      onDone({ root, name: finalName, init: mode === "create" && init });
    } catch (err) {
      pending.current = null;
      setBusy(false);
      if (cancelled.current) return;
      const field = FIELD_OF[causeOf(err)?.code ?? ""];
      if (field) setRefused({ [field]: errorText(err) });
      else toastError(err);
    }
  };

  const cancel = () => {
    if (!busy) return onClose();
    cancelled.current = true;
    pending.current?.cancel?.();
  };
  // Escape is Cancel, which also stops a clone on its way.
  const { box } = useModal<HTMLFormElement>(cancel);

  const choose = async () => {
    if (target) return setPicking(true);
    try {
      const path = await Projects.ChooseFolder();
      if (path) edit("parent", () => setParent(path));
    } catch (err) {
      toastError(err);
    }
  };

  const input = "w-full rounded-md border border-line-strong bg-card px-2.5 py-1.5 text-[13px] outline-none focus:border-accent disabled:opacity-60";
  const labelCls = "text-xs font-medium text-muted-fg";
  const fieldError = (f: Field) => {
    const msg = errorOf(f);
    return msg ? (
      <p id={`addproject-${f}-error`} role="alert" className="text-xs text-red-400 select-text">
        {msg}
      </p>
    ) : null;
  };
  const aria = (f: Field) => (errorOf(f) ? { "aria-invalid": true, "aria-describedby": `addproject-${f}-error` } : {});
  const title = mode === "clone" ? t("addproject.clone.title") : t("addproject.create.title");

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && !busy && onClose()}>
      <form
        ref={box}
        role="dialog"
        aria-modal="true"
        aria-labelledby="addproject-title"
        aria-busy={busy}
        onSubmit={(e) => void submit(e)}
        className="flex w-[480px] max-w-[92vw] flex-col gap-3 rounded-xl border border-line-strong bg-card p-4 shadow-2xl"
      >
        <div>
          <h2 id="addproject-title" className="text-sm font-semibold">
            {title}
          </h2>
          <p className="text-xs text-muted-fg">
            {t("addproject.on", { target: where })}
            {mode === "create" && ` · ${t("addproject.create.hint")}`}
          </p>
        </div>

        {mode === "clone" && (
          <div className="flex flex-col gap-1">
            <label htmlFor="addproject-url" className={labelCls}>
              {t("addproject.clone.url")}
            </label>
            <input
              id="addproject-url"
              autoFocus
              value={url}
              disabled={busy}
              spellCheck={false}
              placeholder={t("addproject.clone.url_hint")}
              onChange={(e) => edit("url", () => setUrl(e.target.value))}
              onBlur={() => setLeft((l) => ({ ...l, url: true }))}
              className={`${input} font-mono`}
              {...aria("url")}
            />
            {fieldError("url")}
          </div>
        )}

        <div className="flex flex-col gap-1">
          <label htmlFor="addproject-parent" className={labelCls}>
            {t("addproject.parent")}
          </label>
          <div className="flex gap-2">
            <input
              id="addproject-parent"
              value={parent}
              disabled={busy}
              spellCheck={false}
              placeholder="/"
              onChange={(e) => edit("parent", () => setParent(e.target.value))}
              onBlur={() => setLeft((l) => ({ ...l, parent: true }))}
              className={`${input} min-w-0 flex-1 font-mono`}
              {...aria("parent")}
            />
            <button type="button" disabled={busy} onClick={() => void choose()} className="shrink-0 rounded-md border border-line-strong px-3 text-xs hover:bg-white/8 disabled:opacity-50">
              {t("addproject.parent_choose")}
            </button>
          </div>
          {fieldError("parent")}
        </div>

        <div className="flex flex-col gap-1">
          <label htmlFor="addproject-name" className={labelCls}>
            {t("addproject.name")}
          </label>
          <input
            id="addproject-name"
            autoFocus={mode === "create"}
            value={finalName}
            disabled={busy}
            spellCheck={false}
            onChange={(e) =>
              edit("name", () => {
                setNameEdited(true);
                setName(e.target.value);
              })
            }
            onBlur={() => setLeft((l) => ({ ...l, name: true }))}
            className={`${input} font-mono`}
            {...aria("name")}
          />
          {fieldError("name")}
        </div>

        {mode === "create" && (
          <label className="flex items-start gap-2 text-[13px]">
            <input type="checkbox" checked={init} disabled={busy} onChange={(e) => setInit(e.target.checked)} className="mt-0.5" />
            <span>
              {t("addproject.create.init")}
              <span className="block text-2xs text-muted-fg">{t("addproject.create.init_hint")}</span>
            </span>
          </label>
        )}

        {busy && mode === "clone" && (
          <p role="status" className="flex items-center gap-2 text-xs text-muted-fg">
            <LoaderCircle className="size-3.5 animate-spin" /> {t("addproject.clone.busy_hint")}
          </p>
        )}

        <div className="mt-1 flex justify-end gap-2">
          <button type="button" onClick={cancel} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
            {t("addproject.cancel")}
          </button>
          <button type="submit" disabled={busy} className="inline-flex items-center gap-1.5 rounded-md bg-accent px-3 py-1.5 text-xs font-medium text-white disabled:opacity-60">
            {busy && <LoaderCircle className="size-3.5 animate-spin" />}
            {busy ? t(mode === "clone" ? "addproject.clone.busy" : "addproject.create.busy") : t(mode === "clone" ? "addproject.clone.submit" : "addproject.create.submit")}
          </button>
        </div>
      </form>
      {picking && server && <RemoteFolderPicker server={server} onPick={(path) => edit("parent", () => setParent(path))} onClose={() => setPicking(false)} />}
    </div>
  );
}

// What a choice opens besides the native picker (the window runs that one):
// the remote folder picker for Browse on a server, the dialogs for Clone and
// Create.
export function AddProjectFlow({
  choice,
  servers,
  onClose,
  onAdded,
}: {
  choice: AddChoice;
  servers: readonly ServerInfo[];
  onClose: () => void;
  onAdded: (root: string, r?: RepoDone & { action: "clone" | "create" }) => void;
}): ReactNode {
  const server = servers.find((s) => s.id === choice.target);
  if (choice.action === "browse") return server ? <RemoteFolderPicker server={server} onAdded={(root) => onAdded(root)} onClose={onClose} /> : null;
  const mode = choice.action;
  return <RepoDialog mode={mode} target={choice.target} servers={servers} onClose={onClose} onDone={(r) => onAdded(r.root, { ...r, action: mode })} />;
}
