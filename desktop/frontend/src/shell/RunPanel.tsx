import { useEffect, useReducer } from "react";
import { Events } from "@wailsio/runtime";
import { Projects, Servers as ServersApi } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { causeOf, type CodeParams } from "../coded";
import { parseRoot } from "../hosts";
import { codedToast, toasts } from "../toasts";
import { useT } from "../i18n";
import { buttons, guardRun, initRunPanel, noRunYet, runCode, runReducer, viewText, type RunOutputEvent } from "../runs";
import { initialServers, serversReducer, type ServerInfo } from "../servers";

// C12's run panel (FR-36..FR-38): start, stop and follow `orch run` of a
// project, on its server or on this Mac. The state and the output rules live
// in runs.ts; this only wires the bound calls and the "run-output" events to
// it. A refusal or a failure of start and stop is a toast, worded for where
// the run is (runCode); a project no run has written a log for yet just shows
// no output.

export function RunPanel({ root, server, running }: { root: string; server: string; running: boolean }) {
  const t = useT();
  const [panel, dispatch] = useReducer(runReducer, undefined, () => initRunPanel(root, running));
  const [servers, onServer] = useReducer(serversReducer, initialServers);
  const local = parseRoot(root).host === "local";
  // The toast's code stays the Go side's, for Details; only its wording changes.
  const fail = (code: string | null | undefined, params: CodeParams, fallback: string) =>
    toasts.push({ ...codedToast("error", runCode(code, root), params, fallback), code: code || undefined });
  const failed = (e: unknown) => {
    const c = causeOf(e);
    fail(c?.code, c?.params ?? null, String((e as Error | null)?.message ?? e));
  };

  useEffect(() => {
    const off = Events.On("server", (ev: { data: ServerInfo }) => onServer(ev.data));
    ServersApi.List().then((list) => (list ?? []).forEach(onServer), () => {});
    return off;
  }, []);

  // The dashboard's run state wins, so a run started elsewhere shows as running.
  useEffect(() => dispatch({ type: "dashboard", running }), [running]);

  useEffect(() => {
    const off = Events.On("run-output", (ev: { data: RunOutputEvent }) => dispatch({ type: "output", event: ev.data }));
    Projects.AttachRunOutput(root, 0).catch((e) => noRunYet(e) || failed(e));
    return off;
  }, [root]);

  const act = async (call: () => Promise<{ running: boolean; error?: string; errorCode?: string; params?: { [k: string]: string | undefined } | null }>) => {
    const gate = guardRun(root, servers);
    if (!gate.ok) return void toasts.push(codedToast("warning", gate.code, gate.params, ""));
    try {
      const st = await call();
      if (st.errorCode || st.error) fail(st.errorCode, st.params, st.error ?? "");
      dispatch({ type: "dashboard", running: st.running });
    } catch (e) {
      failed(e);
    }
  };

  const start = () => act(() => Projects.StartRun(root)).then(() => Projects.AttachRunOutput(root, 0)).catch(() => {});
  const stop = () => {
    dispatch({ type: "stop" });
    return act(() => Projects.StopRun(root, false));
  };
  const stopNow = () => act(() => Projects.StopRun(root, true));

  const text = viewText(panel, (bytes) => t("remote.run.output.skipped", { bytes: String(bytes) }));
  const on = { start, stop, stopNow };
  const label = { start: "remote.run.start", stop: "remote.run.stop", stopNow: "remote.run.stop_now" } as const;
  const btn = "rounded border border-line-strong px-2 py-0.5 hover:bg-white/8";
  return (
    <section aria-label={t("remote.run.title")} className="shrink-0 border-b border-line px-5 py-2 text-xs">
      <div className="flex items-center gap-2">
        <h3 className="font-medium">{local ? t("remote.run.scope_local") : t("remote.run.scope", { server })}</h3>
        <span className="text-muted-fg">{t(panel.stopping ? "remote.run.stopping" : panel.running ? "remote.run.state.running" : "remote.run.state.stopped")}</span>
        <span className="ml-auto flex gap-1">
          {buttons(panel).map((b) => (
            <button key={b} type="button" className={btn} onClick={() => void on[b]()}>
              {t(label[b])}
            </button>
          ))}
        </span>
      </div>
      <pre role="log" className="mt-1 max-h-48 overflow-auto whitespace-pre-wrap font-mono text-2xs">
        {text || t("remote.run.output.empty")}
      </pre>
    </section>
  );
}
