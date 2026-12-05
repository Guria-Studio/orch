import { useEffect, useRef, useState } from "react";
import type { TaskDiffSides } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { languageFor } from "../editor";
import { codedText } from "../coded";
import { useLanguage } from "../i18n";
import { type CodedNotice, diffNotice } from "../taskDiffView";
import { monaco, THEME } from "./monacoSetup";

// The two sides of one task file in Monaco's diff editor, read-only. A chunk of
// its own (Monaco is a few MB): TaskDiffTab loads it lazily, as Files does the
// file editor. Its models live under the orch-diff: scheme, so they never meet
// the file editor's Uri.file(root/path) ones.
const SCHEME = "orch-diff";
const MAX_COMPUTATION_MS = 5000; // a diff that takes longer falls back to a plain one

const uriOf = (side: "base" | "head", path: string) => monaco.Uri.from({ scheme: SCHEME, path: `/${side}/${path}` });

export default function TaskDiffEditor({ path, sides }: { path: string; sides: TaskDiffSides }) {
  useLanguage();
  const host = useRef<HTMLDivElement>(null);
  // Set when Monaco reports it gave up on the diff (maxComputationTime).
  const [notice, setNotice] = useState<CodedNotice | null>(null);

  useEffect(() => {
    if (!host.current) return;
    const lang = languageFor(path, monaco.languages.getLanguages());
    const baseUri = uriOf("base", path);
    const headUri = uriOf("head", path);
    monaco.editor.getModel(baseUri)?.dispose();
    monaco.editor.getModel(headUri)?.dispose();
    // A side that does not exist (an added or deleted file) is an empty text.
    const baseText = sides.Base.missing ? "" : sides.Base.text;
    const headText = sides.Head.missing ? "" : sides.Head.text;
    const original = monaco.editor.createModel(baseText, lang, baseUri);
    const modified = monaco.editor.createModel(headText, lang, headUri);
    setNotice(null);
    const ed = monaco.editor.createDiffEditor(host.current, {
      theme: THEME,
      readOnly: true,
      originalEditable: false,
      renderSideBySide: true,
      // Monaco turns inline below a width breakpoint unless told not to; the
      // task diff is side by side whatever the pane's width (FR-25).
      useInlineViewWhenSpaceIsLimited: false,
      maxComputationTime: MAX_COMPUTATION_MS,
      automaticLayout: true,
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue("--font-mono").trim() || "monospace",
      fontSize: 12,
      lineHeight: 20,
      minimap: { enabled: false },
      scrollBeyondLastLine: false,
      fixedOverflowWidgets: true,
    });
    // Monaco computes the diff after the models are attached and fires
    // onDidUpdateDiff once it has a result; that result's quitEarly is its own
    // early-exit status. The widget has getDiffComputationResult at runtime
    // (diffEditorWidget.js) but not in its typings.
    const widget = ed as unknown as { getDiffComputationResult?: () => { quitEarly: boolean } | null };
    const sub = ed.onDidUpdateDiff(() => setNotice(diffNotice(widget.getDiffComputationResult?.(), MAX_COMPUTATION_MS)));
    ed.setModel({ original, modified });
    return () => {
      sub.dispose();
      ed.setModel(null);
      ed.dispose();
      original.dispose();
      modified.dispose();
    };
  }, [path, sides]);

  return (
    <div className="flex h-full min-h-0 w-full flex-col">
      {notice && (
        <p role="status" className="shrink-0 border-b border-line px-3 py-1.5 text-2xs text-amber-300">
          {codedText(notice.code, notice.params, notice.text)}
        </p>
      )}
      <div ref={host} className="min-h-0 w-full flex-1" />
    </div>
  );
}
