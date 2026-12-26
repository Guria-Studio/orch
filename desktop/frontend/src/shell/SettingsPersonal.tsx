import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { Personal } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { PersonalHook, PersonalOCR, PersonalState } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { copyText } from "../clipboard";
import { fmt, useT } from "../i18n";
import { errorText } from "../taskApi";
import { Select, SettingsGroup, SettingsPage, SettingsRow, StatusBadge } from "./settingsRows";

// Settings > Review and hooks: the person's consent. An approval sends back
// what is on screen, and the Go side refuses it if that is no longer there.
// The rules are all the Go side's (desktop/personal.go).

// How long the Approve buttons take no press after what they are about
// changed, so a click or a key meant for what was there approves nothing.
const SETTLE = 600;

type Load = { state: PersonalState | null; loading: boolean; error: string; notice: "changed" | { failed: string } | null };
const EMPTY: Load = { state: null, loading: true, error: "", notice: null };

export function PersonalSettings({ folders, root }: { folders: { root: string; name: string }[]; root: string }) {
  const t = useT();
  const [picked, setPicked] = useState(root);
  const folder = folders.find((f) => f.root === picked)?.root ?? folders.find((f) => f.root === root)?.root ?? folders[0]?.root ?? "";
  const [load, setLoad] = useState<Load>(EMPTY);
  const [busy, setBusy] = useState(false);
  const [settled, setSettled] = useState(false);
  // The newest question asked: an older answer, of another project, is dropped.
  const asked = useRef(0);

  const read = useCallback(async () => {
    if (!folder) return;
    const n = ++asked.current;
    setLoad(EMPTY);
    setBusy(false);
    try {
      const state = await Personal.Read(folder);
      if (n === asked.current) setLoad({ ...EMPTY, state, loading: false });
    } catch (err) {
      if (n === asked.current) setLoad({ ...EMPTY, loading: false, error: errorText(err) });
    }
  }, [folder]);
  useEffect(() => void read(), [read]);
  useEffect(() => {
    setSettled(false);
    const timer = setTimeout(() => setSettled(true), SETTLE);
    return () => clearTimeout(timer);
  }, [load.state]);

  const approve = async (ask: () => Promise<{ state: PersonalState; changed: boolean }>) => {
    const n = ++asked.current;
    setBusy(true);
    setSettled(false);
    try {
      const answer = await ask();
      if (n === asked.current) setLoad({ ...EMPTY, state: answer.state, loading: false, notice: answer.changed ? "changed" : null });
    } catch (err) {
      if (n === asked.current) {
        setLoad((l) => ({ ...l, notice: { failed: errorText(err) } }));
        setSettled(true);
      }
    } finally {
      if (n === asked.current) setBusy(false);
    }
  };
  const held = busy || !settled;
  const { state, loading, error, notice } = load;

  return (
    <SettingsPage title={t("personal.title")}>
      {folders.length === 0 ? (
        <p className="text-sm text-muted-fg">{t("personal.no_project")}</p>
      ) : (
        <SettingsGroup>
          <SettingsRow title={t("personal.project")} hint={<span className="font-mono break-all select-text">{folder}</span>}>
            <Select value={folder} options={folders.map((f) => ({ value: f.root, label: f.name }))} onChange={setPicked} />
            <button type="button" onClick={() => void read()} className={button}>
              {t("common.refresh")}
            </button>
          </SettingsRow>
        </SettingsGroup>
      )}
      {folders.length > 0 && loading && <p className="text-sm text-muted-fg">{t("personal.loading")}</p>}
      {error && (
        <div className="flex flex-wrap items-center gap-3 text-sm">
          <p role="alert" className="min-w-0 flex-1 break-words text-red-300 select-text">
            {t("personal.error", { error })}
          </p>
          <button type="button" onClick={() => void read()} className={button}>
            {t("common.retry")}
          </button>
        </div>
      )}
      {notice && (
        <p role="alert" className="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm break-words text-amber-300 select-text">
          {notice === "changed" ? t("personal.changed") : t("personal.failed", { error: notice.failed })}
        </p>
      )}
      {state?.server && <OnServer commands={state.commands ?? []} />}
      {state && !state.server && (
        <>
          {state.ocr && <OCR ocr={state.ocr} held={held} onApprove={(shown) => void approve(() => Personal.ApproveOCR(folder, shown))} />}
          <SettingsGroup title={t("personal.hooks_title")}>
            {state.ignored && <Line warn>{t("personal.hooks_ignored", { reason: state.ignored })}</Line>}
            {(state.warnings ?? []).map((w, i) => (
              <Line key={i} warn>
                {w}
              </Line>
            ))}
            {!state.ignored && (state.hooks ?? []).length === 0 && <Line>{t("personal.hooks_empty", { path: state.hooksPath })}</Line>}
            {(state.hooks ?? []).map((h, i) => (
              <Hook key={`${i}:${h.hash}`} hook={h} held={held} onApprove={() => void approve(() => Personal.ApproveHook(folder, h.hash))} />
            ))}
          </SettingsGroup>
        </>
      )}
      {state && <p className="text-xs text-muted-fg">{t("personal.limit")}</p>}
    </SettingsPage>
  );
}

const button = "h-8 shrink-0 rounded-md border border-line-strong px-3 text-[13px] hover:bg-white/8 disabled:opacity-40";

// One deliberate press: not the second click of a double click, and not a key
// held down.
function Approve({ approved, held, onApprove }: { approved: boolean; held: boolean; onApprove: () => void }) {
  const t = useT();
  return (
    <button
      type="button"
      disabled={approved || held}
      onClick={(e) => e.detail < 2 && onApprove()}
      onKeyDown={(e) => e.repeat && e.preventDefault()}
      className={`${button} min-w-28 self-start`}
    >
      {t(approved ? "personal.approved" : "personal.approve")}
    </button>
  );
}

const Badge = ({ approved }: { approved: boolean }) => {
  const t = useT();
  return <StatusBadge tone={approved ? "ok" : "warn"}>{t(approved ? "personal.approved" : "personal.waiting")}</StatusBadge>;
};

const Line = ({ warn, children }: { warn?: boolean; children: ReactNode }) => <p className={`px-4 py-3 text-[13px] break-words select-text ${warn ? "text-amber-300" : "text-muted-fg"}`}>{children}</p>;

function OCR({ ocr, held, onApprove }: { ocr: PersonalOCR; held: boolean; onApprove: (shown: PersonalOCR) => void }) {
  const t = useT();
  if (ocr.problem) {
    return (
      <SettingsGroup title={t("personal.ocr_title")}>
        <Line warn>{ocr.problem}</Line>
      </SettingsGroup>
    );
  }
  const provider = ocr.provider === "openrouter" ? "OpenRouter" : t("personal.ocr_other", { provider: ocr.provider });
  return (
    <SettingsGroup title={t("personal.ocr_title")}>
      <div className="flex flex-col gap-2 px-4 py-3 text-[13px]">
        <p className="break-words select-text">{t("personal.ocr_sentence", { provider, model: ocr.model })}</p>
        <p className="text-xs break-all text-muted-fg select-text">{t("personal.folder", { folder: ocr.folder })}</p>
        <p className="text-xs break-all text-muted-fg select-text">{t("personal.origin", { origin: ocr.origin || t("personal.no_origin") })}</p>
        <div>
          <Badge approved={ocr.approved} />
        </div>
        <Approve approved={ocr.approved} held={held} onApprove={() => onApprove(ocr)} />
      </div>
    </SettingsGroup>
  );
}

// What runs, whole: nothing is cut or scrolled away, and it is drawn in the
// order it is written, whatever the direction of its letters.
const Args = ({ args }: { args: string[] }) => (
  <ul className="flex flex-col gap-0.5 rounded-md border border-line bg-bg px-2 py-1.5 font-mono text-xs select-text">
    {args.map((a, i) => (
      <li key={i} dir="ltr" style={{ unicodeBidi: "bidi-override" }} className="break-all whitespace-pre-wrap">
        {a}
      </li>
    ))}
  </ul>
);

function Hook({ hook, held, onApprove }: { hook: PersonalHook; held: boolean; onApprove: () => void }) {
  const t = useT();
  const at = Date.parse(hook.at);
  return (
    <div className="flex flex-col gap-2 px-4 py-3 text-[13px]">
      <p className="break-words select-text">{t("personal.events", { events: (hook.events ?? []).join(", ") })}</p>
      <p className="text-xs text-muted-fg">{t("personal.command")}</p>
      <Args args={hook.command ?? []} />
      {(hook.covers ?? []).length > 0 && (
        <>
          <p className="text-xs text-muted-fg">{t("personal.covers")}</p>
          <Args args={hook.covers ?? []} />
        </>
      )}
      <p className="text-xs text-muted-fg">{t("personal.timeout", { seconds: hook.timeoutS })}</p>
      <p className="text-xs text-muted-fg">{hook.result ? t("personal.last", { result: hook.result, when: Number.isNaN(at) ? hook.at : fmt.relative(at) }) : t("personal.never")}</p>
      {hook.problem ? (
        <p className="break-words text-amber-300 select-text">{hook.problem}</p>
      ) : (
        <>
          <div>
            <Badge approved={hook.approved} />
          </div>
          <Approve approved={hook.approved} held={held} onApprove={onApprove} />
        </>
      )}
    </div>
  );
}

function OnServer({ commands }: { commands: string[] }) {
  const t = useT();
  if (commands.length === 0) return <p className="text-sm text-muted-fg">{t("personal.server_path")}</p>;
  return (
    <SettingsGroup>
      {commands.map((command) => (
        <div key={command} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
          <p className="min-w-0 flex-1 break-all select-text">{t("personal.server", { command })}</p>
          <button type="button" onClick={() => void copyText(command)} className={button}>
            {t("personal.copy")}
          </button>
        </div>
      ))}
    </SettingsGroup>
  );
}
