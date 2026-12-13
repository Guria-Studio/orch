import { useEffect, useReducer, useState } from "react";
import { Events } from "@wailsio/runtime";
import { Servers as ServersApi } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { errorText } from "../coded";
import { t as tr, useT } from "../i18n";
import { openHome } from "../remoteTerminals";
import { initialServers, serversReducer, type ServerInfo } from "../servers";

// The bare Servers section of the sidebar (F5.8 completes it): the saved
// servers with their state, an add field, connect / disconnect, and a home
// terminal on a connected one. The list and its "server" events go through
// serversReducer.
export function Servers({ onTerminal }: { onTerminal: (server: ServerInfo, id: string) => void }) {
  const t = useT();
  const [state, dispatch] = useReducer(serversReducer, initialServers);
  const [target, setTarget] = useState("");
  const [name, setName] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    // Subscribe before listing, so an event between the two is not lost.
    const off = Events.On("server", (ev: { data: ServerInfo }) => dispatch(ev.data));
    ServersApi.List().then((list) => (list ?? []).forEach((s) => dispatch(s)), () => {});
    return off;
  }, []);

  // Runs a bound call; a refusal shows as its coded text.
  const run = (p: Promise<unknown>) => p.then(() => setError(""), (e) => setError(errorText(e)));
  const add = () => {
    if (!target.trim()) return;
    run(
      ServersApi.Add(target.trim(), name.trim()).then((s) => {
        dispatch(s);
        setTarget("");
        setName("");
      }),
    );
  };
  const openTerminal = (s: ServerInfo) => run(openHome(s.id, 80, 24).then((id) => onTerminal(s, id)));

  return (
    <section aria-label={t("remote.servers.title")} className="px-2 pb-2">
      <div className="flex h-8 items-center text-xs font-semibold text-muted-fg/80">{t("remote.servers.title")}</div>
      <ul>
        {state.servers.map((s) => (
          <li key={s.id} className="flex flex-wrap items-center gap-1 py-0.5 text-[13px]">
            <span className="truncate">{s.name || s.target}</span>
            <span className="text-xs text-muted-fg">{t(`remote.servers.state.${s.state}` as never)}</span>
            <span className="ml-auto flex gap-1 text-xs">
              {s.state === "offline" ? (
                <button type="button" onClick={() => run(ServersApi.Connect(s.id))}>
                  {t("remote.servers.connect")}
                </button>
              ) : (
                <button type="button" onClick={() => run(ServersApi.Disconnect(s.id))}>
                  {t("remote.servers.disconnect")}
                </button>
              )}
              {s.state === "connected" && (
                <button type="button" onClick={() => openTerminal(s)}>
                  {t("remote.servers.open_terminal")}
                </button>
              )}
            </span>
            {s.errorCode && <p className="w-full text-xs text-red-400">{errorText({ message: s.error ?? "", cause: { code: s.errorCode, params: s.params } })}</p>}
          </li>
        ))}
      </ul>
      <div className="flex flex-col gap-1">
        <input
          aria-label={t("remote.servers.target")}
          placeholder={t("remote.servers.target")}
          value={target}
          onChange={(e) => setTarget(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && add()}
          className="rounded-md bg-white/5 px-2 py-1 text-[13px]"
        />
        <input
          aria-label={t("remote.servers.name")}
          placeholder={t("remote.servers.name")}
          value={name}
          onChange={(e) => setName(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && add()}
          className="rounded-md bg-white/5 px-2 py-1 text-[13px]"
        />
        <button type="button" onClick={add} className="self-start text-xs">
          {t("remote.servers.add")}
        </button>
      </div>
      {error && <p role="alert" className="mt-1 text-xs text-red-400">{error}</p>}
    </section>
  );
}

/** The title of a server's home terminal tab. */
export const homeTitle = (s: Pick<ServerInfo, "name" | "target">) => tr("remote.servers.terminal", { name: s.name || s.target });
