// Monaco, set up once for the desktop: its web workers bundled by Vite
// (`?worker`, so they load from the app itself, never a CDN, in the Wails
// webview as in dev), a dark theme from index.css's tokens, and TypeScript's
// checks limited to syntax (one file of a project, without its node_modules,
// would otherwise be all "cannot find module").
// Only the editor view imports this, through a lazy import, so Monaco is a
// chunk of its own that loads the first time a file is edited.
import * as monaco from "monaco-editor";
import EditorWorker from "monaco-editor/editor/editor.worker.js?worker";
import JsonWorker from "monaco-editor/language/json/json.worker.js?worker";
import CssWorker from "monaco-editor/language/css/css.worker.js?worker";
import HtmlWorker from "monaco-editor/language/html/html.worker.js?worker";
import TsWorker from "monaco-editor/language/typescript/ts.worker.js?worker";

// The worker for a language service's label (its language id); the editor's
// own worker (diffs, links, word suggestions) for anything else.
self.MonacoEnvironment = {
  getWorker(_id: string, label: string) {
    switch (label) {
      case "json":
        return new JsonWorker();
      case "css":
      case "scss":
      case "less":
        return new CssWorker();
      case "html":
      case "handlebars":
      case "razor":
        return new HtmlWorker();
      case "typescript":
      case "javascript":
        return new TsWorker();
      default:
        return new EditorWorker();
    }
  },
};

const ts = monaco.typescript;
for (const d of [ts.typescriptDefaults, ts.javascriptDefaults]) {
  d.setDiagnosticsOptions({ noSemanticValidation: true, noSyntaxValidation: false });
  d.setCompilerOptions({ ...d.getCompilerOptions(), jsx: ts.JsxEmit.Preserve, allowJs: true, allowNonTsExtensions: true, target: ts.ScriptTarget.ESNext });
}

// index.css: --color-bg, -fg, -card, -muted, -muted-fg, -sidebar, -accent.
export const THEME = "orch-dark";
monaco.editor.defineTheme(THEME, {
  base: "vs-dark",
  inherit: true,
  rules: [],
  colors: {
    "editor.background": "#0a0a0a",
    "editor.foreground": "#f0f0f0",
    "editor.lineHighlightBackground": "#171717",
    "editor.lineHighlightBorder": "#00000000",
    "editor.selectionBackground": "#8b5cf64d",
    "editor.inactiveSelectionBackground": "#8b5cf626",
    "editorCursor.foreground": "#a78bfa",
    "editorLineNumber.foreground": "#acacac66",
    "editorLineNumber.activeForeground": "#f0f0f0",
    "editorIndentGuide.background1": "#ffffff12",
    "editorIndentGuide.activeBackground1": "#ffffff24",
    "editorWidget.background": "#1c1c1c",
    "editorWidget.border": "#ffffff24",
    "editorSuggestWidget.background": "#1c1c1c",
    "editorSuggestWidget.selectedBackground": "#2a2a2a",
    "editorHoverWidget.background": "#1c1c1c",
    "editorHoverWidget.border": "#ffffff24",
    "focusBorder": "#8b5cf699",
    "scrollbarSlider.background": "#ffffff14",
    "scrollbarSlider.hoverBackground": "#ffffff24",
    "scrollbarSlider.activeBackground": "#ffffff33",
  },
});

export { monaco };
