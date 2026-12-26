import { useEffect, useState } from "react";
import { FilePen } from "lucide-react";
import { projectBase, type ProjectTasks } from "../api";
import { errorText } from "../coded";
import { relInRoot } from "../composer";
import { parseRoot } from "../hosts";
import { useT } from "../i18n";
import { routeText, type RouterAnswer } from "../routeList";

// The routes of model_router.yaml under the project's settings, with the size
// of task each one takes. It only shows: the size is changed in the file.
// A new `reads` reads them again, keeping the rows until the answer is in.
export function RouteList({ project, onOpenFile, reads = 0 }: { project: ProjectTasks; onOpenFile: (path: string) => void; reads?: number }) {
  const t = useT();
  const url = `${projectBase(project)}/api/router`;
  const [state, setState] = useState<{ url: string; data?: RouterAnswer; error?: string }>({ url });
  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const res = await fetch(url);
        const text = await res.text();
        const next = res.ok ? { url, data: JSON.parse(text) as RouterAnswer } : { url, error: text || String(res.status) };
        if (!cancelled) setState(next);
      } catch (err) {
        if (!cancelled) setState({ url, error: errorText(err) });
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [url, reads]);

  // Until this project's answer is in, the last one's is not drawn.
  const { data, error = data?.error } = state.url === url ? state : ({} as typeof state);
  const rel = data ? relInRoot(parseRoot(project.root).path, data.path) : null;
  return (
    <section>
      <div className="mb-1 flex items-center gap-2">
        <h4 className="min-w-0 flex-1 text-2xs font-medium text-muted-fg">{t("shell.routes.title")}</h4>
        {rel && (
          <button type="button" onClick={() => onOpenFile(rel)} className="flex h-6 shrink-0 items-center gap-1 rounded border border-line-strong px-2 text-2xs text-muted-fg hover:bg-white/10 hover:text-fg">
            <FilePen className="size-3" /> model_router.yaml
          </button>
        )}
      </div>
      {error && <p className="break-words text-2xs text-red-300">{error}</p>}
      {data && data.routes.length > 0 && (
        <ul className="divide-y divide-line rounded-md border border-line">
          {data.routes.map((r) => {
            const { size, skills } = routeText(r);
            return (
              <li key={r.key} title={r.cli_model} className="px-2 py-1.5">
                <div className="flex items-center gap-2">
                  <code className="min-w-0 flex-1 break-all font-mono text-2xs text-fg/90">{r.key}</code>
                  <span className="sr-only">{r.cli_model}</span>
                  <span className="shrink-0 text-2xs text-muted-fg">{r.backend}</span>
                  <span className="shrink-0 rounded border border-line-strong px-1 text-3xs text-muted-fg">{size}</span>
                </div>
                {skills && <p className="text-2xs text-muted-fg">{skills}</p>}
              </li>
            );
          })}
        </ul>
      )}
      {data && !error && data.routes.length === 0 && <p className="text-2xs text-muted-fg">{t("shell.routes.none")}</p>}
    </section>
  );
}
