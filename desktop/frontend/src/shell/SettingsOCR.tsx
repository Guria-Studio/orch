import { useCallback, useEffect, useState, type ReactNode } from "react";
import { Browser } from "@wailsio/runtime";
import { Personal } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { PersonalOCR, PersonalOCRTool } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { projectBase, type ProjectTasks } from "../api";
import { useT } from "../i18n";
import { errorText, postJSON } from "../taskApi";
import { useLatest, useOnReturn } from "../reread";
import { Press, button } from "./Press";
import { SettingsGroup, StatusBadge } from "./settingsRows";
import { placeText } from "../hosts";

// Open Code Review in Settings, the one place for it: optional, what there is
// of it on this Mac, and its commands. Nothing is installed or configured but
// by a command the person runs in a terminal tab they see; orch never asks
// for, reads or shows the key.

const DOWNLOAD = "https://github.com/alibaba/open-code-review/releases";
const INSTALL = "brew install open-code-review";
const UPGRADE = "brew upgrade open-code-review";
// A server's, to be run there; this Mac's come from Go, with the folder written
// out. OCR_HOME is orch's own OCR settings, the ones its reviews read.
const SERVER_KEY = 'mkdir -p -m 700 "$HOME/.orch/ocr" && OCR_HOME="$HOME/.orch/ocr" ocr config provider';
const SERVER_TEST = 'OCR_HOME="$HOME/.orch/ocr" ocr llm test';

type Props = {
  ocr: PersonalOCR | null;
  /** The project is on a server: its commands run there. */
  server: boolean;
  /** The folder's orch project, whose config says who reviews; null without one. */
  project: ProjectTasks | null;
  /** Its config changed: read it again. */
  onSaved: () => void;
  held: boolean;
  onApprove: (shown: PersonalOCR) => void;
  /** Runs command in a terminal tab of this project. */
  onRun: (command: string) => void;
};

export function OCRSection({ ocr, server, project, onSaved, held, onApprove, onRun }: Props) {
  const t = useT();
  // A project that asked for it is shown open: its approval waits there.
  const [open, setOpen] = useState(ocr !== null);
  return (
    <SettingsGroup title={t("personal.ocr_title")}>
      <div className="flex flex-col items-start gap-2 px-4 py-3 text-[13px]">
        <p className="text-muted-fg">{t("personal.ocr_optional")}</p>
        {!server && <p>{t(ocr ? "personal.ocr_is_reviewer" : "personal.ocr_not_reviewer")}</p>}
        {ocr && <Approval ocr={ocr} held={held} onApprove={onApprove} />}
        {open && (server ? <OnServer /> : <ThisMac onRun={onRun} />)}
        {open && !server && project && <Use project={project} reviewer={ocr !== null} onSaved={onSaved} />}
        <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} className={button}>
          {t(open ? "personal.ocr_later" : "personal.ocr_setup")}
        </button>
      </div>
    </SettingsGroup>
  );
}

// Whether Open Code Review reviews this project: two keys of its config, saved
// as the Settings of a project are (config.Set). It approves nothing.
function Use({ project, reviewer, onSaved }: { project: ProjectTasks; reviewer: boolean; onSaved: () => void }) {
  const t = useT();
  const [asking, setAsking] = useState(false);
  const [model, setModel] = useState("");
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState("");
  const save = async (name: string, id: string) => {
    setSaving(true);
    setFailed("");
    try {
      await postJSON(`${projectBase(project)}/api/config`, { set: { "verify.reviewer": name, "verify.review_model": id } }, "PATCH");
      onSaved();
    } catch (err) {
      setFailed(errorText(err));
    } finally {
      setSaving(false);
    }
  };
  return (
    <div className="flex flex-col items-start gap-2 border-t border-line pt-2">
      {reviewer ? (
        <Press disabled={saving} onPress={() => void save("", "")}>
          {t("personal.ocr_stop")}
        </Press>
      ) : !asking ? (
        <button type="button" onClick={() => setAsking(true)} className={button}>
          {t("personal.ocr_use")}
        </button>
      ) : (
        <>
          <p className="text-amber-300">{t("personal.ocr_use_warning")}</p>
          <label className="flex flex-col gap-1">
            {t("personal.ocr_model")}
            <input value={model} onChange={(e) => setModel(e.target.value)} spellCheck={false} autoComplete="off" className="h-8 w-72 max-w-full rounded-md border border-line-strong bg-bg px-2 font-mono text-xs" />
          </label>
          <Press disabled={saving || !model.trim()} onPress={() => void save("ocr", model.trim())}>
            {t("personal.ocr_save")}
          </Press>
        </>
      )}
      {failed && (
        <p role="alert" className="break-words text-red-300 select-text">
          {t("personal.ocr_save_failed", { error: failed })}
        </p>
      )}
    </div>
  );
}

function Approval({ ocr, held, onApprove }: { ocr: PersonalOCR; held: boolean; onApprove: (shown: PersonalOCR) => void }) {
  const t = useT();
  if (ocr.problem) return <p className="break-words text-amber-300 select-text">{ocr.problem}</p>;
  const provider = ocr.provider === "openrouter" ? "OpenRouter" : t("personal.ocr_other", { provider: ocr.provider });
  return (
    <>
      <p className="break-words select-text">{t("personal.ocr_sentence", { provider, model: ocr.model })}</p>
      <p className="text-xs break-all text-muted-fg select-text">{t("personal.folder", { folder: placeText(ocr.folder) })}</p>
      <p className="text-xs break-all text-muted-fg select-text">{t("personal.origin", { origin: ocr.origin || t("personal.no_origin") })}</p>
      <StatusBadge tone={ocr.approved ? "ok" : "warn"}>{t(ocr.approved ? "personal.approved" : "personal.waiting")}</StatusBadge>
      <Press disabled={ocr.approved || held} onPress={() => onApprove(ocr)}>
        {t(ocr.approved ? "personal.approved" : "personal.approve")}
      </Press>
    </>
  );
}

const Command = ({ children }: { children: string }) => <code className="rounded border border-line bg-bg px-2 py-1 font-mono text-xs break-all select-text">{children}</code>;
const Note = ({ children }: { children: ReactNode }) => <p className="text-xs text-muted-fg">{children}</p>;

function ThisMac({ onRun }: { onRun: (command: string) => void }) {
  const t = useT();
  const [found, setFound] = useState<{ tool: PersonalOCRTool } | { error: string } | null>(null);
  const latest = useLatest();
  // quiet: a read nobody asked for. It does not say it is checking, and its
  // failure keeps what was found.
  const check = useCallback(
    async (quiet = false) => {
      const take = latest.ask();
      if (!quiet) setFound(null);
      try {
        const tool = await Personal.OCRTool();
        if (take()) setFound({ tool });
      } catch (err) {
        if (!quiet && take()) setFound({ error: errorText(err) });
      }
    },
    [latest],
  );
  useEffect(() => void check(), [check]);
  useOnReturn(() => void check(true));

  const tool = found && "tool" in found ? found.tool : null;
  // Another program called ocr gets no command of ours.
  const ours = tool && !tool.other ? tool : null;
  const words = () => {
    if (!found) return t("personal.ocr_checking");
    if ("error" in found) return t("personal.ocr_unchecked", { error: found.error });
    const { installed, version, minimum, tooOld, problem, brew, other } = found.tool;
    if (!installed) return t("personal.ocr_missing");
    if (other) return t("personal.ocr_unchecked", { error: t("personal.ocr_other_program", { path: other }) });
    if (problem) return t("personal.ocr_unchecked", { error: problem });
    if (!tooOld) return t("personal.ocr_installed", { version });
    const old = t("personal.ocr_old", { version, minimum });
    return brew ? `${old} ${t("personal.ocr_update", { command: UPGRADE })}` : old;
  };
  return (
    <div className="flex flex-col items-start gap-2 border-t border-line pt-2">
      <p className="break-words select-text">{words()}</p>
      {ours && !ours.installed && ours.brew && (
        <>
          <Command>{INSTALL}</Command>
          <Press onPress={() => onRun(INSTALL)}>{t("personal.ocr_install")}</Press>
        </>
      )}
      {ours && ((!ours.installed && !ours.brew) || ours.tooOld) && (
        <button type="button" title={DOWNLOAD} onClick={() => void Browser.OpenURL(DOWNLOAD)} className={button}>
          {t("personal.ocr_download")}
        </button>
      )}
      {ours?.installed && ours.keyCommand && (
        <>
          <Note>{t("personal.ocr_key_note")}</Note>
          <Command>{ours.keyCommand}</Command>
          <Press onPress={() => onRun(ours.keyCommand)}>{t("personal.ocr_key")}</Press>
          <Note>{t("personal.ocr_test_note")}</Note>
          <Command>{ours.testCommand}</Command>
          <Press onPress={() => onRun(ours.testCommand)}>{t("personal.ocr_test")}</Press>
        </>
      )}
      {found && (
        <button type="button" onClick={() => void check()} className={button}>
          {t("personal.ocr_recheck")}
        </button>
      )}
    </div>
  );
}

// The approval's command is with the project's others (OnServer in
// SettingsPersonal).
function OnServer() {
  const t = useT();
  return (
    <div className="flex flex-col items-start gap-2 border-t border-line pt-2">
      <p>{t("personal.ocr_server")}</p>
      {[INSTALL, SERVER_KEY, SERVER_TEST].map((c) => (
        <Command key={c}>{c}</Command>
      ))}
      <Note>{t("personal.ocr_key_note_server")}</Note>
      <Note>{t("personal.ocr_test_note")}</Note>
    </div>
  );
}
