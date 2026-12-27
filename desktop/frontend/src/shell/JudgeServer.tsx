import { useEffect, useId, useState } from "react";
import { copyOrSay } from "../clipboard";
import { useT } from "../i18n";
import "../i18n/judge";
import { judgeWindow, type JudgeState, type JudgeStatus } from "../judge";
import { CodeGoes } from "./JudgeCodeGoes";
import { button } from "./Press";
import { SettingsGroup, SettingsRow } from "./settingsRows";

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

/** What the server has, read only: nothing here changes it. */
export function ServerState({ state }: { state: JudgeState }) {
  const t = useT();
  const d = state.destinations.find((x) => x.id === state.destination);
  const row = (title: string, value: string) => (
    <SettingsRow title={title}>
      <span className="text-[13px] break-all select-text">{value}</span>
    </SettingsRow>
  );
  if (!d) return null;
  return (
    <SettingsGroup>
      {row(t("judge.where"), t(`judge.name_${d.id}` as "judge.name_own"))}
      {d.editable && d.address && row(t("judge.address"), d.address)}
      {row(t("judge.model"), state.model)}
      {row(t("judge.key"), t(state.keys[d.id] ? "judge.key_saved" : d.keyRequired ? "judge.key_missing" : "judge.key_optional"))}
      <div className="px-4 py-3 text-[13px]">
        <CodeGoes destination={d.id} model={state.model} />
      </div>
    </SettingsGroup>
  );
}

export function ServerCommands({ folder, destination, model, address, on, configured }: { folder: string; destination: string; model: string; address: string; on: boolean; configured: boolean }) {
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
  // One command line: pasted whole, no later line is read as the key.
  const set = commands.slice(0, -1).join(" &&\n");
  return (
    <div className="space-y-4">
      <Commands title={t(on ? "judge.server_again" : "judge.server_on")} text={set} copy />
      {configured && <Commands title={t("judge.server_off")} text={commands[commands.length - 1]} />}
    </div>
  );
}

// Wrapped between words, never inside one.
function Commands({ title, text, copy }: { title: string; text: string; copy?: boolean }) {
  const t = useT();
  const id = useId();
  return (
    <div role="group" aria-labelledby={id} className="space-y-2 rounded-lg border border-line-strong/70 bg-card/50 px-4 py-3">
      <div className="flex flex-wrap items-center gap-2">
        <p id={id} className="min-w-0 flex-1 basis-40 text-sm text-muted-fg">
          {title}
        </p>
        {copy && (
          <button type="button" onClick={() => void copyOrSay(text)} className={button}>
            {t("judge.copy")}
          </button>
        )}
      </div>
      <code className="block overflow-x-auto font-mono text-xs whitespace-pre-wrap select-text">
        {text.split(/(\s+)/).map((word, i) =>
          i % 2 ? (
            word
          ) : (
            // A flag stays whole; only a long value may break inside.
            <span key={i} className={`inline-block max-w-full ${word.startsWith("-") ? "whitespace-nowrap" : "[overflow-wrap:anywhere]"}`}>
              {word}
            </span>
          ),
        )}
      </code>
    </div>
  );
}
