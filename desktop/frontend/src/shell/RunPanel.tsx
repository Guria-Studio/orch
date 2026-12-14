import { useEffect, useReducer, useState } from "react";
import { Events } from "@wailsio/runtime";
import { Projects, Servers as ServersApi } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { codedText, errorText } from "../coded";
import { useT } from "../i18n";
import { buttons, guardRun, initRunPanel, runReducer, viewText, type RunOutputEvent } from "../runs";
import { initialServers, serversReducer, type ServerInfo } from "../servers";

// C12's run panel (FR-36..FR-38): start, stop and follow `orch run` of a remote
// project. The state and the output rules live in runs.ts; this only wires the
// bound calls and the "run-output" events to it.

export function RunPanel({ root, server, running }: { root: string; server: string; running: boolean }) {
  const t = useT();
  const [panel, dispatch] = useReducer(runReducer, undefined, () => initRunPanel(root, running));
  const [servers, onServer] = useReducer(serversReducer, initialServers);
  const [error, setError] = useState("");

  useEffect(() => {
    const off = Events.On("server", (ev: { data: ServerInfo }) => onServer(ev.data));
    ServersApi.List().then((list) => (list ?? []).forEach(onServer), () => {});
    return off;
  }, []);

  // The dashboard's run state wins, so a run started elsewhere shows as running.
  useEffect(() => dispatch({ type: "dashboard", running }), [running]);

  useEffect(() => {
    const off = Events.On("run-output", (ev: { data: RunOutputEvent }) => dispatch({ type: "output", event: ev.data }));
    Projects.AttachRunOutput(root, 0).catch((e) => setError(errorText(e)));
    return off;
  }, [root]);

  const act = async (call: () => Promise<{ running: boolean; error?: string; errorCode?: string; params?: { [k: string]: string | undefined } | null }>) => {
    const gate = guardRun(root, servers);
    if (!gate.ok) return setError(codedText(gate.code, gate.params, ""));
    setError("");
    try {
      const st = await call();
      if (st.errorCode || st.error) setError(codedText(st.errorCode, st.params, st.error ?? ""));
      dispatch({ type: "dashboard", running: st.running });
    } catch (e) {
      setError(errorText(e));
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
        <h3 className="font-medium">{t("remote.run.scope", { server })}</h3>
        <span className="text-muted-fg">{t(panel.stopping ? "remote.run.stopping" : panel.running ? "remote.run.state.running" : "remote.run.state.stopped")}</span>
        <span className="ml-auto flex gap-1">
          {buttons(panel).map((b) => (
            <button key={b} type="button" className={btn} onClick={() => void on[b]()}>
              {t(label[b])}
            </button>
          ))}
        </span>
      </div>
      {error && (
        <p role="alert" className="mt-1 text-red-400">
          {error}
        </p>
      )}
      <pre role="log" className="mt-1 max-h-48 overflow-auto whitespace-pre-wrap font-mono text-2xs">
        {text || t("remote.run.output.empty")}
      </pre>
    </section>
  );
}
