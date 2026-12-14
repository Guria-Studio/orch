import { useEffect, useState } from "react";
import type { Session } from "../../bindings/github.com/Guria-Studio/orch/internal/workspace/models";
import { Servers as ServersApi } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { errorText } from "../coded";
import { getLocale, useT } from "../i18n";

// A server's live terminals and chats that have no tab in this app (C12,
// FR-18): each can be attached to, or ended after a confirmation. The server
// owns the list; this only renders it and calls the bound methods.

const when = (iso: string) => {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString(getLocale());
};

export function RemoteSessions({ serverId, name, hasTab, onAttach }: { serverId: string; name: string; hasTab?: (session: Session) => boolean; onAttach: (session: Session) => void }) {
  const t = useT();
  const [sessions, setSessions] = useState<Session[] | null>(null);
  const [ending, setEnding] = useState<string | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let live = true;
    ServersApi.Sessions(serverId).then(
      (list) => live && setSessions(list ?? []),
      (e) => live && (setSessions([]), setError(errorText(e))),
    );
    return () => {
      live = false;
    };
  }, [serverId]);

  const end = (s: Session) =>
    ServersApi.EndSession(serverId, s.ID).then(
      () => {
        setSessions((l) => (l ?? []).filter((x) => x.ID !== s.ID));
        setEnding(null);
        setError("");
      },
      (e) => {
        setEnding(null);
        setError(errorText(e));
      },
    );

  const shown = (sessions ?? []).filter((s) => !hasTab?.(s));
  const btn = "rounded px-1 hover:bg-white/8";
  return (
    <section aria-label={t("remote.servers.sessions", { name })} className="w-full text-xs">
      <h3 className="font-medium text-muted-fg">{t("remote.servers.sessions", { name })}</h3>
      {sessions && shown.length === 0 && <p className="text-muted-fg">{t("remote.servers.sessions_empty")}</p>}
      <ul>
        {shown.map((s) => {
          const title = s.Title || s.Dir || s.ID;
          return (
            <li key={s.ID} className="flex flex-wrap items-center gap-1 py-0.5">
              <span className="text-muted-fg">{t(s.Kind === "chat" ? "remote.servers.session.chat" : "remote.servers.session.terminal")}</span>
              <span className="truncate">{title}</span>
              {s.Started && <span className="text-muted-fg">{t("remote.servers.session.started", { when: when(s.Started) })}</span>}
              {ending === s.ID ? (
                <span role="alertdialog" aria-label={title} className="ml-auto flex gap-1">
                  <button type="button" className={btn} onClick={() => setEnding(null)}>
                    {t("remote.servers.cancel")}
                  </button>
                  <button type="button" className={`${btn} text-red-300`} onClick={() => void end(s)}>
                    {t("remote.servers.session.end")}
                  </button>
                </span>
              ) : (
                <span className="ml-auto flex gap-1">
                  <button type="button" className={btn} onClick={() => onAttach(s)}>
                    {t("remote.servers.session.attach")}
                  </button>
                  <button type="button" className={btn} onClick={() => setEnding(s.ID)}>
                    {t("remote.servers.session.end")}
                  </button>
                </span>
              )}
            </li>
          );
        })}
      </ul>
      {error && (
        <p role="alert" className="text-red-400">
          {error}
        </p>
      )}
    </section>
  );
}
