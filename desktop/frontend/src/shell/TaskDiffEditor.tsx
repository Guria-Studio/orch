import { useEffect, useRef } from "react";
import type { TaskDiffSides } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { languageFor } from "../editor";
import { monaco, THEME } from "./monacoSetup";

// The two sides of one task file in Monaco's diff editor, read-only. A chunk of
// its own (Monaco is a few MB): TaskDiffTab loads it lazily, as Files does the
// file editor. Its models live under the orch-diff: scheme, so they never meet
// the file editor's Uri.file(root/path) ones.
const SCHEME = "orch-diff";
const MAX_COMPUTATION_MS = 5000; // a diff that takes longer falls back to a plain one

const uriOf = (side: "base" | "head", path: string) => monaco.Uri.from({ scheme: SCHEME, path: `/${side}/${path}` });

export default function TaskDiffEditor({ path, sides }: { path: string; sides: TaskDiffSides }) {
  const host = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!host.current) return;
    const lang = languageFor(path, monaco.languages.getLanguages());
    const baseUri = uriOf("base", path);
    const headUri = uriOf("head", path);
    monaco.editor.getModel(baseUri)?.dispose();
    monaco.editor.getModel(headUri)?.dispose();
    const original = monaco.editor.createModel(sides.Base.text, lang, baseUri);
    const modified = monaco.editor.createModel(sides.Head.text, lang, headUri);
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
    ed.setModel({ original, modified });
    return () => {
      ed.setModel(null);
      ed.dispose();
      original.dispose();
      modified.dispose();
    };
  }, [path, sides]);

  return <div ref={host} className="h-full min-h-0 w-full" />;
}
