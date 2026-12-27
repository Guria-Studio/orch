import { useEffect, useState } from "react";
import { copyText } from "../clipboard";
import { useT } from "../i18n";
import "../i18n/judge";
import { judgeWindow, type JudgeState, type JudgeStatus } from "../judge";
import { button } from "./Press";
import { SettingsGroup } from "./settingsRows";

// What the Judge section does differently for a project on a server, in one
// place: today it only reads the server's state and offers commands to run there.

/** The window's state with the server's own choice, approval and key over it. */
export function withServerState(own: JudgeState, status: JudgeStatus): JudgeState {
  const c = status.configured;
  return {
    ...own,
    destination: c.destination,
    model: c.model,
    on: c.on,
    approved: c.approved,
    keys: { [c.destination]: c.key_set },
    destinations: own.destinations.map((d) => (d.id === c.destination && c.url ? { ...d, address: c.url } : d)),
  };
}

export function ServerCommands({ folder, destination, model, address }: { folder: string; destination: string; model: string; address: string }) {
  const t = useT();
  const [commands, setCommands] = useState<string[] | null>(null);
  useEffect(() => {
    let live = true;
    judgeWindow.commands(folder, destination, model, address).then(
      (c) => live && setCommands(c),
      () => live && setCommands([]),
    );
    return () => void (live = false);
  }, [folder, destination, model, address]);
  if (!commands) return null;
  if (commands.length === 0) return <p className="text-sm text-muted-fg">{t("judge.server_path")}</p>;
  return (
    <div className="space-y-2">
      <p className="text-sm text-muted-fg">{t("judge.server")}</p>
      <SettingsGroup>
        {commands.map((command) => (
          <div key={command} className="flex flex-wrap items-center gap-3 px-4 py-3">
            <code className="min-w-0 flex-1 font-mono text-xs break-all select-text">{command}</code>
            <button type="button" onClick={() => void copyText(command)} className={button}>
              {t("judge.copy")}
            </button>
          </div>
        ))}
      </SettingsGroup>
    </div>
  );
}
