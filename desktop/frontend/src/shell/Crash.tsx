import { errorText } from "../coded";
import { useT } from "../i18n";

// What shows where a render threw (ErrorBoundary). Imported statically, never
// lazily: a fallback that needs a chunk could fail too. It reads no store.
// Only files' unsaved text survives both reloads: it lives outside React
// (editor.ts), unlike what is typed in a conversation or in a form.

type Props = { error: unknown; onReload: () => void };

function Crash({ title, button, error, onReload }: Props & { title: string; button: string }) {
  const t = useT();
  return (
    <div role="alert" className="flex h-full flex-col items-center justify-center gap-2 overflow-auto p-6 text-center text-sm">
      <p className="font-medium text-fg">{title}</p>
      <pre className="max-h-40 max-w-full shrink-0 overflow-auto font-mono text-[11px] whitespace-pre-wrap break-all text-muted-fg select-text">{errorText(error)}</pre>
      <p className="text-muted-fg">{t("shell.crash.drafts")}</p>
      <button type="button" onClick={onReload} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
        {button}
      </button>
    </div>
  );
}

export function PaneCrash(props: Props) {
  const t = useT();
  return <Crash {...props} title={t("shell.crash.pane")} button={t("shell.crash.reload_pane")} />;
}

export function WindowCrash(props: Props) {
  const t = useT();
  return (
    // The title strip went with the window: this one still moves it.
    <div className="flex h-full flex-col">
      <div className="drag h-[var(--titlebar-h)] shrink-0" />
      <div className="min-h-0 flex-1">
        <Crash {...props} title={t("shell.crash.window")} button={t("shell.crash.reload_window")} />
      </div>
    </div>
  );
}
