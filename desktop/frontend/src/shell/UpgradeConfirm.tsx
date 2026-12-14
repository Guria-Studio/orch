import { useEffect, useRef, useState } from "react";
import { Servers as ServersApi } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { errorText } from "../coded";
import { useT } from "../i18n";
import type { ServerInfo } from "../servers";

// The question a server of another build asks before its daemon is replaced
// (FR-14): lists the sessions the update would end and answers
// Servers.AnswerUpgrade. Cancel keeps the server on its build and its sessions.

export function UpgradeConfirm({ server, to = "—" }: { server: ServerInfo; to?: string }) {
  const t = useT();
  const [error, setError] = useState("");
  const [working, setWorking] = useState(false);
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => cancel.current?.focus(), []);
  const ask = server.upgrade;
  if (!ask) return null;
  const name = server.name || server.target;
  const sessions = ask.sessions ?? [];
  const answer = (endSessions: boolean) => {
    setWorking(true);
    ServersApi.AnswerUpgrade(server.id, endSessions).then(
      () => setError(""),
      (e) => (setError(errorText(e)), setWorking(false)),
    );
  };
  return (
    <div role="alertdialog" aria-labelledby={`upgrade-${server.id}-title`} className="flex w-full flex-col gap-1 rounded-md bg-amber-300/10 p-1.5 text-xs">
      <span id={`upgrade-${server.id}-title`} className="font-medium text-amber-300">
        {t("remote.servers.upgrade.title", { name })}
      </span>
      <span>{t("remote.servers.upgrade.body", { from: ask.from, to, sessions: sessions.length })}</span>
      <ul className="list-disc pl-4">
        {sessions.map((s) => (
          <li key={s.ID}>{s.Title || s.Dir || s.ID}</li>
        ))}
      </ul>
      {error && (
        <p role="alert" className="text-red-400">
          {error}
        </p>
      )}
      <span className="flex gap-2">
        <button ref={cancel} type="button" disabled={working} className="rounded border border-line-strong px-2 py-0.5 hover:bg-white/8 disabled:opacity-50" onClick={() => answer(false)}>
          {t("remote.servers.upgrade.later")}
        </button>
        <button type="button" disabled={working} className="rounded bg-red-600 px-2 py-0.5 font-medium text-white hover:bg-red-500 disabled:opacity-50" onClick={() => answer(true)}>
          {t("remote.servers.upgrade.confirm")}
        </button>
      </span>
    </div>
  );
}
