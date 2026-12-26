import { lazy, Suspense, useEffect, useReducer, useRef, useState, type ReactNode, type Ref } from "react";
import { AlertTriangle, LoaderCircle } from "lucide-react";
import { Files } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { FileContent, TaskDiffSides } from "../models";
import { onceLoader } from "../chunkLoad";
import { diskEvent, docReducer, draftOf, dropDraft, editable, inTaskWorktree, keepDraft, keepViewState, languageFor, openingText, viewStateOf, watchViewState, writeOutcome, type Doc, type DocEvent } from "../editor";
import { tabKey } from "../tabs";
import { hostOf, modelUri } from "../hosts";
import { clampReveal, onReveal, takeReveal, type Reveal } from "../reveal";
import { t as tr, useT } from "../i18n";
import { codedToast, errorToast, toasts, type ToastInput } from "../toasts";
import { remoteGuard, type ServersState } from "../servers";
import { isGone, reportGone } from "../worktrees";
import { monaco, THEME } from "./monacoSetup";
import { ErrorBoundary } from "./ErrorBoundary";

// The diff that Compare shows, a chunk of its own as for a task's diff
// (TaskDiffTab); a failed load is swapped for a new one, so the next Compare
// tries again.
const loadDiff = onceLoader(() => import("./TaskDiffEditor"));
const diffLazy = () =>
  lazy(() =>
    loadDiff().catch((err: unknown) => {
      TaskDiffEditor = diffLazy();
      throw err;
    }),
  );
let TaskDiffEditor = diffLazy();
const diffSide = (text: string) => ({ text, missing: false, binary: false, tooLarge: false });

// A binding error as a toast, in the person's language; a worktree that is gone is also reported, so its list refreshes (FR-6).
const failure = (err: unknown, root: string): ToastInput => {
  if (isGone(err)) reportGone(root);
  return errorToast(err);
};
// A save that did not go through, said in a toast; the editor is back to idle with its edits.
const saveFailed = (t: ToastInput): ToastInput => ({ ...t, text: tr("files.editor.save_failed", { error: t.text }) });

// The saves that run, by tab key: the text sent, the version it was typed on
// and the one it writes over (another one for Overwrite and Save it again). A
// tab can be left while it saves and shown again before the answer: the editor
// mounted by then goes on with the save when its text comes from the one sent
// (its draft has that base), and gets the answer through landed.
type Running = { text: string; base: string; expected: string; landed?: (ev: DocEvent) => void };
const running = new Map<string, Running>();

// A text file in Monaco: ⌘S saves through Files.Write, which refuses when the
// file changed on disk since it was read (a banner offers Reload or
// Overwrite). Unsaved text outlives this view (editor.ts drafts), so another
// tab can be shown and this one comes back as it was left; the tab bar shows
// the dot and closing asks. In a task's worktree, the first save asks first.
// A save or reload that fails is a toast; the conflict and the worktree
// question stay in the editor, with their buttons.
// file is what the disk has, as TextView last read it, and gone that it was
// deleted: a clean tab takes a new text in place, and unsaved text is left
// alone, under a banner that says what happened (diskEvent). Only Reload ever
// replaces unsaved text.
// Compare, on a banner with a file on disk behind it, reads that file again and
// lays a read-only diff over the editor, which stays mounted and takes no keys.
// onDisk: the text and version now on disk, after a save or a reload.
// Loaded lazily (Files.tsx), so Monaco is its own chunk.
// ponytail: the model (and its undo history) is disposed when another tab is
// shown; keeping models while their tab is open would keep undo across tabs.
export default function FileEditor({ root, path, file, gone = false, toolbar, onDisk, servers }: { root: string; path: string; file: FileContent; gone?: boolean; toolbar?: ReactNode; onDisk: (text: string, version: string) => void; servers?: ServersState }) {
  const t = useT();
  const key = tabKey({ kind: "file", root, path });
  const host = useRef<HTMLDivElement>(null);
  const model = useRef<monaco.editor.ITextModel | null>(null);
  const editor = useRef<monaco.editor.IStandaloneCodeEditor | null>(null);
  // While the server is not connected the text and its draft stay, but typing and saving stop (D23, FR-34).
  const offline = servers ? remoteGuard("save", root, servers) : null;
  const locked = !!offline && !offline.ok;
  const lockedRef = useRef(locked);
  lockedRef.current = locked;
  const offlineRef = useRef(offline);
  offlineRef.current = offline;
  useEffect(() => editor.current?.updateOptions({ readOnly: locked }), [locked]);
  const savedAlt = useRef(-1); // the model's alternative version id when it matched the disk
  const [dirty, setDirty] = useState(false);
  const [doc, setDoc] = useState<Doc>(() => ({ version: draftOf(key)?.base ?? file.version, save: { kind: "idle" } }));
  // The document as of now: a key, a poll or a second ⌘S can come before the next render.
  const docRef = useRef(doc);
  const dispatch = (e: DocEvent) => setDoc((docRef.current = docReducer(docRef.current, e)));
  const [notice, setNotice] = useState<"changed" | "gone" | null>(null); // what happened on disk under this text
  const worktree = inTaskWorktree(root, path);
  const [guard, setGuard] = useState<{ expected?: string } | null>(null); // asking before the first save in a worktree
  const allowed = useRef(false);
  const onDiskRef = useRef(onDisk);
  onDiskRef.current = onDisk;
  // Compare's diff: what was on disk and here when it was pressed.
  const [compared, setCompared] = useState<TaskDiffSides | null>(null);
  // The disk's version the last diff showed, kept once it is closed: Keep mine
  // accepts that one, until the text is on a version again (a save, a load).
  const seen = useRef<string | null>(null);
  const asked = useRef(0); // only the answer to the last Compare counts, and none after closeCompare
  const closeCompare = () => {
    asked.current++;
    setCompared(null);
  };
  const view = useRef<HTMLDivElement>(null);
  const closeButton = useRef<HTMLButtonElement>(null);
  const wasCompared = useRef(false);
  // A banner's button takes the focus away with it when its banner goes, so
  // the buttons ask for it to be in the text again.
  const [toText, focusText] = useReducer((n: number) => n + 1, 0);
  // The diff takes the focus and gives it back to the editor, but never from
  // elsewhere in the window: the answer can come after the person has moved on.
  useEffect(() => {
    const at = document.activeElement;
    if (at === document.body || view.current?.contains(at)) {
      if (compared) closeButton.current?.focus();
      else if (toText || wasCompared.current) editor.current?.focus();
    }
    wasCompared.current = !!compared;
  }, [compared, toText]);

  // Whether the model differs from what was last on disk (undoing back to it
  // is clean again); the draft keeps the text current, for the markdown
  // reader and for when this tab is shown again. Its listeners hear only
  // when a tab turns dirty or clean.
  const setting = useRef(false); // the disk's text is being put in the model: that is no edit
  const check = () => {
    const m = model.current;
    if (!m || setting.current) return;
    const d = m.getAlternativeVersionId() !== savedAlt.current;
    setDirty(d);
    if (d) keepDraft(key, { root, path, text: m.getValue(), base: docRef.current.version });
    else dropDraft(key);
  };

  const fail = (t: ToastInput) => {
    toasts.push(t);
    dispatch({ type: "dismiss" });
  };

  const save = async (expected?: string) => {
    const m = model.current;
    if (!m || docRef.current.save.kind === "saving") return;
    closeCompare();
    const refused = offlineRef.current;
    if (refused && !refused.ok) return fail(saveFailed(codedToast("warning", refused.code, refused.params, `${refused.params.server} is offline`)));
    if (worktree && !allowed.current) return setGuard({ expected });
    const alt = m.getAlternativeVersionId();
    const text = m.getValue();
    const base = docRef.current.version;
    const run: Running = { text, base, expected: expected ?? base };
    running.set(key, run);
    dispatch({ type: "save" });
    let ev: DocEvent = { type: "dismiss" };
    try {
      ev = writeOutcome(await Files.Write(root, path, text, run.expected));
    } catch (err) {
      toasts.push(saveFailed(failure(err, root)));
    }
    const mine = running.get(key) === run; // no editor opened since on another text
    if (mine) running.delete(key);
    if (model.current === m) {
      dispatch(ev);
      if (ev.type !== "saved") return;
      savedAlt.current = alt;
      seen.current = null;
      check(); // still dirty when typed on while it saved, now on the new version
      onDiskRef.current(text, ev.version);
    } else if (mine && run.landed) {
      run.landed(ev);
    } else if (mine && ev.type === "saved") {
      // No editor shows the tab: its draft must not come back as older than its
      // own save. The markdown reader of the same tab may still be there.
      const left = draftOf(key);
      if (left?.base === base) {
        if (left.text === text) dropDraft(key);
        else keepDraft(key, { ...left, base: ev.version });
      }
      onDiskRef.current(text, ev.version);
    }
  };
  const saveRef = useRef(save);
  saveRef.current = save;

  // The answer to a save that the editor before this one asked for. The text
  // is saved when it is still the one sent; but when the disk is known to have
  // moved on since, it exists only here, and it stays as unsaved text on top
  // of its own version.
  const landed = (run: Running, ev: DocEvent) => {
    const m = model.current!;
    dispatch(ev);
    if (ev.type !== "saved") return;
    const at = file.version;
    if (at === run.expected || at === ev.version) {
      if (m.getValue() === run.text) savedAlt.current = m.getAlternativeVersionId();
      onDiskRef.current(run.text, ev.version);
    }
    check();
  };
  const landedRef = useRef(landed);
  landedRef.current = landed;

  // Puts the disk's text in the editor, with the cursor, selection, scroll and
  // folds where they were. The undo history starts again: a step back from here
  // would be to a text the disk no longer has.
  // The editor lets go of the model meanwhile: under setValue it shows every
  // line again, and a fold that comes back equal is not hidden again (Monaco
  // 0.58, hiddenRangeModel.js). That draws the editor anew, so the focus, in
  // the text or in its find box, is given back too.
  const load = (m: monaco.editor.ITextModel, c: FileContent) => {
    const ed = editor.current!;
    const view = ed.saveViewState();
    const inText = ed.hasTextFocus();
    const at = host.current?.contains(document.activeElement) ? (document.activeElement as HTMLElement) : null;
    ed.setModel(null);
    setting.current = true;
    try {
      m.setValue(c.text);
    } finally {
      setting.current = false;
      ed.setModel(m);
    }
    if (view) ed.restoreViewState(view);
    if (inText) ed.focus();
    else at?.focus();
    savedAlt.current = m.getAlternativeVersionId();
    seen.current = null;
    dispatch({ type: "loaded", version: c.version });
    check(); // clean: the draft goes
    setNotice(null);
  };

  // Drops the edits and loads what is on disk now. What was typed or saved
  // after the button was pressed is not among those edits: the answer is
  // dropped then, and the banner, if there is still a reason for it, stays.
  const reload = async () => {
    const m = model.current;
    if (!m) return;
    closeCompare();
    const alt = m.getAlternativeVersionId();
    const { version } = docRef.current;
    const saving = () => docRef.current.save.kind === "saving";
    try {
      const c = await Files.Read(root, path);
      if (model.current !== m || saving() || m.getAlternativeVersionId() !== alt || docRef.current.version !== version) return;
      if (!editable(c)) return fail({ kind: "error", text: t("files.editor.not_editable") });
      load(m, c);
      onDiskRef.current(c.text, c.version);
      focusText();
    } catch (err) {
      if (saving()) toasts.push(failure(err, root)); // that save goes on
      else fail(failure(err, root));
    }
  };

  // The text stays, unsaved, now on top of the version on disk, which the next
  // save replaces. No undo leads to that version, so none makes the tab clean.
  // After a Compare the version accepted is the one it showed: one that arrived
  // since gets the banner again.
  const keepMine = () => {
    const version = seen.current ?? file.version;
    seen.current = null;
    closeCompare();
    dispatch({ type: "loaded", version });
    savedAlt.current = -1;
    check();
    setNotice(file.version && file.version !== version ? "changed" : null);
    focusText();
  };

  // Reads the disk now and shows it beside the text of this moment. What was
  // read is also what the tab knows of the disk (onDisk), so a conflict's
  // Overwrite replaces the version shown. An answer that a save, another button
  // or another file got ahead of is dropped; a failure changes nothing.
  const compare = async () => {
    const m = model.current;
    if (!m) return;
    const n = ++asked.current;
    const mine = m.getValue();
    const { version } = docRef.current;
    const stale = () => n !== asked.current || model.current !== m || docRef.current.save.kind === "saving" || docRef.current.version !== version;
    try {
      const c = await Files.Read(root, path);
      if (stale()) return;
      if (!editable(c)) return void toasts.push({ kind: "error", text: t("files.editor.not_editable") });
      seen.current = c.version;
      setCompared({ Base: diffSide(c.text), Head: diffSide(mine) });
      if (docRef.current.save.kind === "conflict") dispatch({ type: "conflict", disk: c.version });
      onDiskRef.current(c.text, c.version);
    } catch (err) {
      if (!stale()) toasts.push(failure(err, root));
    }
  };

  useEffect(() => {
    if (!host.current) return;
    const draft = draftOf(key);
    // A save can have ended since the first render, and moved the draft.
    const version = draft?.base ?? file.version;
    if (version !== docRef.current.version) dispatch({ type: "loaded", version });
    const run = running.get(key);
    if (run && draft?.base === run.base) {
      run.landed = (ev) => landedRef.current(run, ev);
      dispatch({ type: "save" });
    } else running.delete(key); // that text was let go: its save says nothing of this one
    // Locally a real path (the TS worker reads .tsx as TSX; Uri.file encodes odd names); on a server orch-remote://<id>/<path>, so two servers never share a model.
    const uri = hostOf(root) === "local" ? monaco.Uri.file(`${root}/${path}`) : monaco.Uri.parse(modelUri(root, path));
    monaco.editor.getModel(uri)?.dispose();
    const m = monaco.editor.createModel(openingText(key, file.text), languageFor(path, monaco.languages.getLanguages()), uri);
    model.current = m;
    savedAlt.current = draft ? -1 : m.getAlternativeVersionId();
    const ed = monaco.editor.create(host.current, {
      model: m,
      theme: THEME,
      automaticLayout: true,
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue("--font-mono").trim() || "monospace",
      fontSize: 12,
      lineHeight: 20,
      minimap: { enabled: false },
      scrollBeyondLastLine: false,
      renderLineHighlight: "line",
      padding: { top: 8 },
      fixedOverflowWidgets: true,
      readOnly: lockedRef.current,
    });
    editor.current = ed;
    ed.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => void saveRef.current());
    const sub = m.onDidChangeContent(check);
    setDirty(!!draft);
    // Where the tab was left (cursor, scroll, folds), kept by key; a move of the file moves it (editor.ts moveViewState).
    const view = viewStateOf(key);
    if (view) ed.restoreViewState(view as monaco.editor.ICodeEditorViewState);
    const unwatch = watchViewState(key, () => ed.saveViewState?.());
    ed.focus();
    // A search result: select the match and centre its line. The same tab
    // moves to a second result while mounted; the text and draft stay as they are.
    const reveal = (r: Reveal) => {
      closeCompare(); // the line asked for is in the editor, not in the diff
      const c = clampReveal(r, m.getLineCount(), (l) => m.getLineLength(l));
      ed.setSelection({ startLineNumber: c.line, startColumn: c.column!, endLineNumber: c.line, endColumn: c.column! + (c.length ?? 0) });
      ed.revealLineInCenter(c.line);
    };
    const pending = takeReveal(key);
    if (pending) reveal(pending);
    const offReveal = onReveal(key, reveal);
    return () => {
      if (run) run.landed = undefined;
      offReveal();
      unwatch();
      keepViewState(key, ed.saveViewState?.());
      // The draft, if any, is already current; a discarded one stays gone.
      sub.dispose();
      ed.dispose();
      editor.current = null;
      m.dispose();
      model.current = null;
    };
    // A new text of the file is the next effect's; another file remounts this.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);

  const s = doc.save;
  // What the disk has against what is here: at mount (a draft may be older),
  // when TextView says something new, and once a save has ended. A save tells
  // TextView its version in the same step, so file is never older than doc
  // here. Whether the text is unsaved is asked of the model: a key may have
  // come after the last render. A text the disk has by now is not unsaved. One
  // under the diff is not replaced either, though it was undone to clean: it is
  // what the diff shows, and the person is deciding.
  useEffect(() => {
    const m = model.current;
    if (!m) return;
    const unsaved = m.getValue() !== file.text && (!!compared || m.getAlternativeVersionId() !== savedAlt.current);
    const event = diskEvent(docRef.current, { version: file.version, gone }, unsaved);
    if (event === "reload") load(m, file);
    else setNotice(event === "none" ? null : event);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [file, gone, s.kind]);

  return (
    <div
      ref={view}
      className="flex h-full flex-col outline-none"
      tabIndex={-1}
      onKeyDown={(e) => {
        if (!compared || e.key !== "Escape") return;
        e.preventDefault();
        e.stopPropagation();
        closeCompare();
      }}
    >
      <div className="flex h-8 shrink-0 items-center gap-2 border-b border-line px-3 text-2xs text-muted-fg">
        <span className="min-w-0 truncate" title={path}>{path}</span>
        {dirty && <span className="size-1.5 shrink-0 rounded-full bg-fg/80" aria-label={t("files.editor.unsaved")} title={t("files.editor.unsaved")} />}
        {s.kind === "saving" ? (
          <span className="flex items-center gap-1"><LoaderCircle className="size-3 animate-spin" />{t("files.editor.saving")}</span>
        ) : dirty ? (
          <span>{t("files.editor.save_hint")}</span>
        ) : null}
        {worktree && <span className="flex items-center gap-1 text-yellow-500/90" title={t("files.editor.worktree")}><AlertTriangle className="size-3" />{t("files.editor.worktree_short")}</span>}
        <div className="ml-auto">{toolbar}</div>
      </div>
      {offline && !offline.ok && (
        <Banner tone="warn" text={t("remote.offline.notice", { server: offline.params.server, since: offline.params.since || "—" })}>{null}</Banner>
      )}
      {guard && (
        <Banner tone="warn" text={t("files.editor.worktree")}>
          <BannerButton onClick={() => { setGuard(null); allowed.current = true; void save(guard.expected); focusText(); }}>{t("files.editor.save_anyway")}</BannerButton>
          <BannerButton onClick={() => { setGuard(null); focusText(); }}>{t("common.cancel")}</BannerButton>
        </Banner>
      )}
      {s.kind === "conflict" && (
        <Banner tone="warn" text={s.disk ? t("files.editor.conflict") : t("files.editor.conflict_gone")}>
          {s.disk && !compared && <BannerButton onClick={() => void compare()}>{t("files.editor.compare")}</BannerButton>}
          <BannerButton onClick={() => void reload()} disabled={!s.disk}>{t("files.editor.reload")}</BannerButton>
          <BannerButton onClick={() => { void save(s.disk); focusText(); }}>{s.disk ? t("files.editor.overwrite") : t("files.editor.recreate")}</BannerButton>
        </Banner>
      )}
      {notice && s.kind === "idle" && !guard && (
        <Banner tone="warn" text={t(notice === "gone" && dirty ? "files.editor.gone_unsaved" : `files.editor.${notice}`)}>
          {notice === "gone" ? (
            <BannerButton onClick={() => { void save(""); focusText(); }}>{t("files.editor.recreate")}</BannerButton>
          ) : (
            <>
              {!compared && <BannerButton onClick={() => void compare()}>{t("files.editor.compare")}</BannerButton>}
              <BannerButton onClick={() => void reload()}>{t("files.editor.reload")}</BannerButton>
              <BannerButton onClick={keepMine}>{t("files.editor.keep_mine")}</BannerButton>
            </>
          )}
        </Banner>
      )}
      <div className="relative min-h-0 flex-1">
        <div ref={host} data-editor-host className="h-full isolate" inert={!!compared} />
        {compared && <Compare path={path} scope={key} sides={compared} closeRef={closeButton} onClose={closeCompare} />}
      </div>
    </div>
  );
}

// The disk on the left, the unsaved text on the right, over the editor.
function Compare({ path, scope, sides, closeRef, onClose }: { path: string; scope: string; sides: TaskDiffSides; closeRef: Ref<HTMLButtonElement>; onClose: () => void }) {
  const t = useT();
  const labels = [t("files.editor.compare_disk"), t("files.editor.compare_mine")] as const;
  const message = (text: string, role: "status" | "alert") => <p role={role} className="p-6 text-center text-sm text-muted-fg">{text}</p>;
  return (
    <div role="group" aria-label={t("files.editor.compare")} className="absolute inset-0 z-10 flex flex-col bg-bg">
      <div className="flex shrink-0 items-center gap-2 border-b border-line px-3 py-1 text-2xs text-muted-fg">
        {labels.map((label) => (
          <span key={label} className="min-w-0 flex-1 truncate">{label}</span>
        ))}
        <button ref={closeRef} type="button" onClick={onClose} className="shrink-0 rounded-md border border-line-strong px-2 py-0.5 text-xs text-fg hover:bg-white/10">
          {t("files.editor.compare_close")}
        </button>
      </div>
      <div className="min-h-0 flex-1">
        <ErrorBoundary fallback={() => message(t("taskdiff.editor_failed"), "alert")}>
          <Suspense fallback={message(t("taskdiff.loading"), "status")}>
            <TaskDiffEditor path={path} scope={scope} sides={sides} labels={labels} />
          </Suspense>
        </ErrorBoundary>
      </div>
    </div>
  );
}

function Banner({ tone, text, children }: { tone: "warn" | "error"; text: string; children: ReactNode }) {
  return (
    <div role="alert" className={`flex shrink-0 items-center gap-2 border-b px-3 py-1.5 text-xs ${tone === "error" ? "border-red-500/30 bg-red-500/10 text-red-300" : "border-yellow-500/30 bg-yellow-500/10 text-yellow-200"}`}>
      <AlertTriangle className="size-3.5 shrink-0" />
      <span className="min-w-0 flex-1 select-text">{text}</span>
      {children}
    </div>
  );
}

function BannerButton({ onClick, disabled, children }: { onClick: () => void; disabled?: boolean; children: ReactNode }) {
  return (
    <button type="button" onClick={onClick} disabled={disabled} className="shrink-0 rounded-md border border-line-strong px-2 py-0.5 text-fg hover:bg-white/10 disabled:opacity-40">
      {children}
    </button>
  );
}
