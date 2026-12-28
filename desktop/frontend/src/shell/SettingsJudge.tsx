import { Fragment, useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";
import type { ProjectTasks } from "../api";
import { hostLabel, parseRoot, placeText } from "../hosts";
import type { ServerInfo } from "../servers";
import { getLocale, useT, type MessageKey } from "../i18n";
import "../i18n/judge";
import { answerText, noAnswer } from "../i18n/judge";
import { judgeWindow, readRunConditions, readStatus, type DestinationInfo, type JudgeState, type JudgeStatus, type RunConditions, type Shown, type TestResult } from "../judge";
import { causeOf, codedText } from "../coded";
import { errorText } from "../taskApi";
import { CodeGoes, useReceiver } from "./JudgeCodeGoes";
import { ServerCommands, ServerState, withServerState } from "./JudgeServer";
import { Press, button } from "./Press";
import { Select, SettingsGroup, SettingsRow, StatusBadge, Switch, TextInput } from "./settingsRows";

// Settings > Judge (F32.2.T2): the optional second opinion. Opening it only
// reads. On or off, where and with which model are the person's own, per
// project folder; nothing of the project is sent until they approve it.

// How long Approve takes no press after it appears (as SettingsPersonal).
const SETTLE = 600;

type Folder = { root: string; name: string; project?: ProjectTasks | null };
type Choice = { destination: string; model: string };

/** Opens a project's settings at a config key. */
type OpenConfig = (root: string, key: string) => void;

// A path breaks between its folders, and inside one only when that is too long.
const bySegments = (path: string) =>
  path.split("/").map((part, i) => (
    <Fragment key={i}>
      {i > 0 && (
        <>
          /<wbr />
        </>
      )}
      {part}
    </Fragment>
  ));

type Translate = ReturnType<typeof useT>;

const offline = (err: unknown) => causeOf(err)?.code === "remote.offline";

// A coded error in the person's language; the judge's own also name the server.
// A server that is offline is said here, once: `since` is its last contact, for
// an error that brings none.
function reasonOf(err: unknown, server: string, t: Translate, since?: string) {
  const c = causeOf(err);
  if (server && offline(err)) {
    const at = new Date(c?.params?.since || since || "");
    // Go's zero time is a server never heard from.
    return at.getFullYear() > 1970 ? t("judge.server_offline_since", { server, time: at.toLocaleTimeString(getLocale(), { hour: "2-digit", minute: "2-digit" }) }) : t("judge.server_offline", { server });
  }
  return c ? codedText(c.code, { ...c.params, server }, errorText(err)) : errorText(err);
}

/** A write that may or may not have reached the server. */
const unconfirmed = (err: unknown) => ["judge.unconfirmed", "remote.offline"].includes(causeOf(err)?.code ?? "");

/** Another window or person set another address than the one shown. */
const moved = (err: unknown) => causeOf(err)?.code === "judge.address_changed";

type Difference = { field: "folder" | "origin" | "destination" | "model" | "address"; before: string; now: string };

/** What of `shown` is no longer so. */
function differences(shown: Shown, state: JudgeState): Difference[] {
  const destination = state.destination || shown.destination;
  const all: Difference[] = [
    { field: "folder", before: shown.folder, now: state.folder },
    { field: "origin", before: shown.origin, now: state.origin },
    { field: "destination", before: shown.destination, now: destination },
    { field: "model", before: shown.model, now: state.model || shown.model },
    { field: "address", before: shown.address, now: state.destinations.find((d) => d.id === destination)?.address ?? "" },
  ];
  return all.filter((d) => d.before !== d.now);
}

export function JudgeSettings({ folders, root, servers = [], onOpenConfig }: { folders: Folder[]; root: string; servers?: readonly ServerInfo[]; onOpenConfig?: OpenConfig }) {
  const t = useT();
  const mine = folders.filter((f) => f.project);
  const [picked, setPicked] = useState(root);
  const folder = mine.find((f) => f.root === picked) ?? mine.find((f) => f.root === root) ?? mine[0];
  const host = folder ? parseRoot(folder.root).host : "local";
  const info = servers.find((s) => s.id === host);
  const server = host === "local" ? "" : hostLabel(host, servers);
  const where = (at: string) => {
    const { host, path } = parseRoot(at);
    return host === "local" ? path : `${hostLabel(host, servers)} · ${path}`;
  };
  return (
    <section className="space-y-6">
      {folder?.project ? (
        <>
          <Judge key={folder.root} folder={folder.root} project={folder.project} server={server} connection={info?.state} lastContact={info?.lastContact} onOpenConfig={onOpenConfig}>
            <SettingsGroup>
              <SettingsRow title={t("judge.project")} hint={<span className="font-mono break-words select-text">{bySegments(where(folder.root))}</span>}>
                <Select value={folder.root} options={mine.map((f) => ({ value: f.root, label: f.name }))} onChange={setPicked} />
              </SettingsRow>
            </SettingsGroup>
          </Judge>
        </>
      ) : (
        <>
          <Header />
          <p className="text-sm text-muted-fg">{t("judge.no_project")}</p>
        </>
      )}
    </section>
  );
}

function Header({ children }: { children?: React.ReactNode }) {
  const t = useT();
  const [how, setHow] = useState(false);
  return (
    <header className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-lg font-semibold tracking-tight">{t("judge.title")}</h2>
        <span className="rounded-full border border-line-strong px-2 py-px text-2xs text-muted-fg">{t("judge.optional")}</span>
        <div className="ml-auto flex flex-wrap items-center justify-end gap-2 @max-[28rem]/settings:ml-0 @max-[28rem]/settings:w-full @max-[28rem]/settings:justify-start">{children}</div>
      </div>
      <p className="text-sm text-muted-fg">
        {t("judge.what")}{" "}
        <button type="button" aria-expanded={how} onClick={() => setHow(!how)} className="text-accent-soft underline-offset-2 hover:underline">
          {t("judge.how")}
        </button>
      </p>
      {how && (
        <div className="space-y-2 rounded-lg border border-line-strong/70 bg-card/50 px-4 py-3 text-[13px]">
          <ul className="list-disc space-y-1 pl-4">
            {(["judge.good_1", "judge.good_2", "judge.good_3", "judge.good_4"] as const).map((key) => (
              <li key={key}>{t(key)}</li>
            ))}
          </ul>
          <p className="font-medium">{t("judge.limits_title")}</p>
          <p className="text-muted-fg">{t("judge.limits")}</p>
        </div>
      )}
    </header>
  );
}

type Loaded = { state: JudgeState; status: JudgeStatus | null };

async function load(folder: string, project: ProjectTasks): Promise<Loaded> {
  const [own, status] = await Promise.all([judgeWindow.read(folder), readStatus(project).catch(() => undefined)]);
  return { state: own.server && !own.supported && status ? withServerState(own, status) : own, status: status ?? null };
}

const modelOf = (state: JudgeState, destination: string) => (state.destination === destination && state.model) || (state.destinations.find((d) => d.id === destination)?.models[0]?.id ?? "");

// What orch needs of a project to ask the judge at all, each with what it does.
const NEEDS = [
  { condition: "verify", key: "verify.enabled", does: "judge.does_verify" },
  { condition: "worktree", key: "dispatch.worktree_mode", does: "judge.does_worktree" },
] as const;

type JudgeProps = { folder: string; project: ProjectTasks; server: string; connection?: string; lastContact?: string; onOpenConfig?: OpenConfig; children: React.ReactNode };

function Judge({ folder, project, server, connection, lastContact, onOpenConfig, children }: JudgeProps) {
  const t = useT();
  const [data, setData] = useState<Loaded | null>(null);
  const [error, setError] = useState("");
  const [choice, setChoice] = useState<Choice>({ destination: "openrouter", model: "" });
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  // An approval refused because what was shown is no longer there.
  const [changed, setChanged] = useState<Difference[] | null>(null);
  // A server's write that may or may not be done; `seen`: read again since.
  const [unsure, setUnsure] = useState<{ seen: boolean } | null>(null);
  const [failed, setFailed] = useState("");
  const [keyOpen, setKeyOpen] = useState(false);
  // A server's address is only written into its commands.
  const [serverAddress, setServerAddress] = useState<Record<string, string>>({});
  const [runs, setRuns] = useState<RunConditions | null>(null);

  // Read again when the window reads the project again: its settings are
  // changed beside this screen.
  useEffect(() => {
    let live = true;
    void readRunConditions(project).then((r) => live && setRuns(r));
    return () => void (live = false);
  }, [project]);

  // Why a server's state could not be read again: what is shown stays, and
  // nothing is pressed until it answers.
  const [gone, setGone] = useState<{ text: string; alone: boolean } | null>(null);
  // An address a server's person has yet to confirm.
  const [newAddress, setNewAddress] = useState<{ id: string; address: string } | null>(null);
  // Counts the answers, so a field takes again what was saved or kept.
  const [answers, setAnswers] = useState(0);
  const section = useRef<HTMLDivElement>(null);
  // Each read and write counts: a read that a later one passed says nothing.
  const turn = useRef(0);
  const shownRef = useRef<Loaded | null>(null);
  shownRef.current = data;
  const busyRef = useRef(false);
  busyRef.current = busy;
  const keyRef = useRef(false);
  keyRef.current = keyOpen;

  const follow = (state: JudgeState) => {
    const destination = state.destination || "openrouter";
    setChoice({ destination, model: modelOf(state, destination) });
  };

  // force: a write failed, so the screen goes back to what is there.
  const read = async (force = false) => {
    const mine = ++turn.current;
    try {
      const next = await load(folder, project);
      if (mine !== turn.current) return;
      const before = shownRef.current?.state;
      setData(next);
      setAnswers((n) => n + 1);
      setError("");
      setGone(null);
      setUnsure((u) => u && { seen: true });
      const moved = !!before && (before.destination !== next.state.destination || before.model !== next.state.model);
      const typing = keyRef.current || (document.activeElement instanceof HTMLInputElement && !!section.current?.contains(document.activeElement));
      if (!before || force || (moved && next.state.destination && !typing)) {
        setAsking(false);
        follow(next.state);
      }
    } catch (err) {
      if (mine !== turn.current) return;
      const text = reasonOf(err, server, t, lastContact);
      if (shownRef.current) setGone({ text, alone: !!server && offline(err) });
      else setError(server && offline(err) ? text : t("judge.error", { error: text }));
    }
  };
  const readRef = useRef(read);
  readRef.current = read;

  // Read when the section opens, and a server's again when the window gets the
  // focus or its connection changes: others set it up too.
  useEffect(() => {
    void readRef.current();
  }, [folder, connection]);
  useEffect(() => {
    if (!server) return;
    const again = () => void (!busyRef.current && readRef.current());
    window.addEventListener("focus", again);
    return () => window.removeEventListener("focus", again);
  }, [server]);

  /** What to say of a write that failed; a server is read again, never written again. */
  const failure = (err: unknown) => {
    const old = causeOf(err)?.code === "judge.server_unsupported";
    if (server && (unconfirmed(err) || old)) void readRef.current(true);
    // Read again to show the address there is now; the choice on screen stays.
    else if (moved(err)) void readRef.current();
    if (server && unconfirmed(err)) {
      // The section says it, once, with what the read finds.
      setUnsure({ seen: false });
      return "";
    }
    return reasonOf(err, server, t, lastContact);
  };

  const failureRef = useRef(failure);
  failureRef.current = failure;

  const act = useCallback(async (work: () => Promise<void>) => {
    setBusy(true);
    setFailed("");
    setUnsure(null);
    setChanged(null);
    turn.current++;
    try {
      await work();
    } catch (err) {
      setFailed(failureRef.current(err));
    } finally {
      setAnswers((n) => n + 1);
      setBusy(false);
    }
  }, []);

  if (error || !data) {
    return (
      <>
        <Header />
        {children}
        {error ? (
          <div className="space-y-2">
            <p role="alert" className="text-sm break-words text-red-300 select-text">
              {error}
            </p>
            {server && (
              <button type="button" onClick={() => void read()} className={button}>
                {t("judge.try_again")}
              </button>
            )}
          </div>
        ) : (
          <p className="text-sm text-muted-fg">{t("judge.loading")}</p>
        )}
      </>
    );
  }

  const { state, status } = data;
  // An older server's state is only read: commands run there set it up.
  const readOnly = state.server && !state.supported;
  const off = busy || !!gone;
  const where = (id: string) => (id ? t(`judge.name_${id}` as "judge.name_own") : "");
  const valueOf = (field: Difference["field"], value: string) => (field === "destination" ? where(value) : value || (field === "origin" ? t("judge.no_origin") : "—"));
  if (readOnly && !status) {
    return (
      <>
        <Header />
        {children}
        <p className="text-sm text-amber-300">{t("judge.old_server")}</p>
        <p className="text-sm text-amber-300">{t("judge.server_upgrade")}</p>
      </>
    );
  }

  const found = state.destinations.find((d) => d.id === choice.destination);
  const info = found && readOnly ? { ...found, address: serverAddress[found.id] ?? found.address } : found;
  const hasKey = !!state.keys[choice.destination];
  // What keeps it from sending anything, whatever the file says.
  const missing = readOnly && !state.destination ? null : !choice.model ? "model" : info?.keyRequired && !hasKey ? "key" : info?.editable && !info.address ? "address" : null;
  const on = state.on && state.approved && !missing;
  const waiting = !on && !missing && !!state.destination && !state.suggested && !state.approved;
  const lacking = NEEDS.filter((n) => runs?.[n.condition] === false);
  const blocked = on && lacking.length > 0;
  const status1 = missing ? (`judge.missing_${missing}` as const) : blocked ? "judge.state_blocked" : on ? "judge.state_on" : waiting ? "judge.state_waiting" : "judge.state_off";
  const show = (next: JudgeState) => setData((d) => d && { ...d, state: next });

  const choose = (next: Choice) => {
    setChoice(next);
    setAsking(false);
    setChanged(null);
    setKeyOpen(false);
    setNewAddress(null);
    // An older server's choice is only written into its commands.
    if (readOnly) return;
    // No model: nothing to save, but it must not go on with the one before.
    if (!next.model && !state.on) return;
    void act(async () => {
      const saved = next.model ? await judgeWindow.choose(folder, next.destination, next.model) : await judgeWindow.setOn(folder, false);
      show(saved);
      if (next.model && saved.model) setChoice((c) => (c.destination === next.destination && c.model === next.model ? { destination: c.destination, model: saved.model } : c));
    });
  };
  const toggle = (next: boolean) => {
    // What is chosen and approved already needs no question.
    if (next && !(state.approved && state.destination === choice.destination && state.model === choice.model)) return setAsking(true);
    setAsking(false);
    void act(async () => show(await judgeWindow.setOn(folder, next)));
  };
  const revoke = () => void act(async () => show(await judgeWindow.revoke(folder)));
  const approve = (shown: Shown) =>
    void act(async () => {
      const answer = await judgeWindow.approve(folder, shown);
      setAsking(false);
      show(answer.state);
      setChanged(answer.changed ? differences(shown, answer.state) : null);
    });

  const counted = status?.configured.destination === state.destination && status?.configured.model === state.model;
  const agreement = state.destination && counted ? status?.agreement : undefined;
  return (
    <div ref={section} className="space-y-6">
      <Header>
        <span className="shrink-0 whitespace-nowrap">
          {/* With the server gone, this is what it was, not what it is. */}
          <StatusBadge tone={gone ? "muted" : missing || blocked ? "warn" : on ? "ok" : waiting ? "warn" : "muted"}>{gone ? t("judge.as_last_read", { state: t(status1) }) : t(status1)}</StatusBadge>
        </span>
        {waiting && !readOnly && !asking && (
          <button type="button" disabled={off} onClick={() => setAsking(true)} className={button}>
            {t("judge.approve_more")}
          </button>
        )}
        <Switch on={on} label={t("judge.title")} disabled={off || readOnly || (!on && !!missing)} onChange={toggle} />
      </Header>
      {gone && (
        <div role="alert" className="flex flex-wrap items-center gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm text-amber-300">
          <p className="min-w-0 flex-1 basis-48 break-words select-text">{gone.alone ? gone.text : t("judge.server_gone", { server, reason: gone.text })}</p>
          <button type="button" onClick={() => void read()} className={button}>
            {t("judge.try_again")}
          </button>
        </div>
      )}
      {lacking.length > 0 && (
        <div role="group" aria-labelledby="judge-blocked" className="space-y-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm">
          <h3 id="judge-blocked" className="font-semibold text-amber-300">
            {t(on ? "judge.state_blocked" : "judge.blocked_off")}
          </h3>
          <p className="text-muted-fg">{t("judge.blocked_lead")}</p>
          <ul className="divide-y divide-amber-500/20">
            {lacking.map((n) => {
              const name = t(`shell.config.f.${n.key}`);
              return (
                <li key={n.key} className="flex flex-wrap items-center justify-between gap-2 py-2">
                  <div className="min-w-0 flex-1 basis-48">
                    <p className="font-semibold">{name}</p>
                    <p className="text-[13px] text-muted-fg">{t(n.does)}</p>
                  </div>
                  {onOpenConfig && (
                    <button type="button" aria-label={t("judge.open_setting", { name })} onClick={() => onOpenConfig(folder, n.key)} className={button}>
                      {t("judge.open")}
                    </button>
                  )}
                </li>
              );
            })}
          </ul>
        </div>
      )}
      {agreement && agreement.compared > 0 && (
        <p className="text-sm">
          {agreement.compared < agreement.min
            ? t("judge.few", { n: agreement.compared, min: agreement.min })
            : [
                t("judge.agreed", { agreed: agreement.agreed, compared: agreement.compared }),
                agreement.problems ? t("judge.warned", { problems: agreement.problems, warned: agreement.warned }) : "",
              ].join(" ").trim()}
        </p>
      )}
      {!on && state.suggested && <p className="text-xs text-muted-fg">{t("judge.state_suggested")}</p>}
      {!on && !readOnly && missing && (
        <div className="flex flex-wrap items-center gap-2">
          <p className="text-xs text-muted-fg">{t(`judge.need_${missing}`)}</p>
          {missing === "key" && !keyOpen && (
            <button type="button" disabled={off} onClick={() => setKeyOpen(true)} className={button}>
              {t(server ? "judge.key_go" : "judge.key_add")}
            </button>
          )}
        </div>
      )}
      {asking && info && <Consent shown={{ folder: state.folder, origin: state.origin, destination: choice.destination, model: choice.model, address: info.address }} busy={off} server={server} onApprove={approve} onCancel={() => setAsking(false)} />}
      {changed && (
        <div role="alert" className="space-y-1 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm text-amber-300">
          {server && changed.length > 0 ? (
            <>
              <p>{t("judge.changed_server", { server })}</p>
              <ul className="list-disc pl-4 [overflow-wrap:anywhere] select-text">
                {changed.map((d) => (
                  <li key={d.field}>{t(`judge.changed_${d.field}` as "judge.changed_model", { before: valueOf(d.field, d.before), now: valueOf(d.field, d.now) })}</li>
                ))}
              </ul>
            </>
          ) : (
            <p>{t("judge.changed")}</p>
          )}
        </div>
      )}
      {unsure && (
        <p role="alert" className="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm text-amber-300">
          {unsure.seen && !gone ? t("judge.unconfirmed", { server }) : t("code.judge.unconfirmed", { server })}
        </p>
      )}
      {failed && (
        <p role="alert" className="text-sm break-words text-red-300 select-text">
          {t("judge.failed", { error: failed })}
        </p>
      )}
      <p className="text-xs text-muted-fg">{t("judge.when")}</p>
      {children}
      {readOnly ? (
        <>
          <p className="text-sm text-amber-300">{t("judge.server_upgrade")}</p>
          {state.destination ? (
            <>
              <ServerState state={state} />
              <ServerCommands folder={folder} destination={choice.destination} model={choice.model} address={info?.editable ? info.address : ""} on={on} configured />
            </>
          ) : (
            <>
              <p className="text-sm text-muted-fg">{t("judge.pick_for_commands")}</p>
              <Cards destinations={state.destinations} value={choice.destination} onChange={(destination) => choose({ destination, model: modelOf(state, destination) })} />
              <ServerCommands folder={folder} destination={choice.destination} model={choice.model} address={info?.editable ? info.address : ""} on={on} configured={false} />
              {info && (
                <SettingsGroup>
                  {info.editable && (
                    <SettingsRow key={`address:${info.id}`} title={t("judge.address")} stacked>
                      <TextInput value={info.address} mono onSave={(address) => setServerAddress((a) => ({ ...a, [info.id]: address }))} />
                    </SettingsRow>
                  )}
                  <div className="px-4 py-3 text-[13px]">
                    <CodeGoes destination={info.id} model={choice.model} />
                  </div>
                </SettingsGroup>
              )}
            </>
          )}
        </>
      ) : (
        <>
          <fieldset disabled={!!gone} className="min-w-0 space-y-6">
            <Cards destinations={state.destinations} value={choice.destination} onChange={(destination) => choose({ destination, model: modelOf(state, destination) })} />
            {info && (
              <SettingsGroup>
                {info.editable && (
                  <SettingsRow
                    key={`address:${info.id}`}
                    title={t("judge.address")}
                    stacked
                    hint={server ? t("judge.server_localhost", { server }) : undefined}
                  >
                    <TextInput
                      value={newAddress?.id === info.id ? newAddress.address : info.address}
                      revision={answers}
                      mono
                      onSave={(address) => {
                        // A server's is confirmed first: it drops more than this project's.
                        if (server) setNewAddress({ id: info.id, address });
                        else void act(async () => show(await judgeWindow.setAddress(folder, info.id, address)));
                      }}
                    />
                  </SettingsRow>
                )}
                {newAddress?.id === info.id && (
                  <div role="group" aria-label={t("judge.address_change")} className="space-y-2 px-4 py-3 text-[13px]">
                    <p className="text-amber-300 [overflow-wrap:anywhere] select-text">{t("judge.address_confirm", { address: newAddress.address, server })}</p>
                    <div className="flex flex-wrap items-start gap-2">
                      <Press
                        tone="primary"
                        disabled={off}
                        onPress={() => {
                          setNewAddress(null);
                          void act(async () => show(await judgeWindow.setAddress(folder, newAddress.id, newAddress.address)));
                        }}
                      >
                        {t("judge.address_change")}
                      </Press>
                      <button type="button" className={button} onClick={() => setNewAddress(null)}>
                        {t("judge.cancel")}
                      </button>
                    </div>
                  </div>
                )}
                <Model key={`model:${info.id}`} info={info} model={choice.model} revision={answers} onChange={(model) => choose({ destination: info.id, model })} />
                <Key
                  key={`key:${info.id}`}
                  folder={folder}
                  info={info}
                  server={server}
                  saved={hasKey}
                  editing={keyOpen}
                  setEditing={setKeyOpen}
                  onState={(next) => {
                    turn.current++;
                    setUnsure(null);
                    show(next);
                  }}
                  onFail={failure}
                />
                <div className="px-4 py-3 text-[13px]">
                  <CodeGoes destination={info.id} model={choice.model} />
                  <Price info={info} model={choice.model} />
                </div>
                <Test key={`${info.id}:${choice.model}:${info.address}:${hasKey}`} folder={folder} server={server} destination={info.id} model={choice.model} address={info.address} disabled={!!missing} onMoved={(err) => setFailed(failure(err))} />
              </SettingsGroup>
            )}
          </fieldset>
        </>
      )}
      {!readOnly && state.approved && (
        <Press onPress={revoke} disabled={off}>
          {t("judge.revoke")}
        </Press>
      )}
    </div>
  );
}

// The four places, as a radiogroup: one card in the tab order, the arrows move
// the choice and the focus with it.
function Cards({ destinations, value, onChange }: { destinations: DestinationInfo[]; value: string; onChange: (id: string) => void }) {
  const t = useT();
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const current = Math.max(0, destinations.findIndex((d) => d.id === value));
  const pick = (i: number) => {
    const next = (i + destinations.length) % destinations.length;
    refs.current[next]?.focus();
    if (destinations[next].id !== value) onChange(destinations[next].id);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    pick(current + step);
  };
  return (
    <div className="space-y-2">
      <h3 id="judge-where" className="px-0.5 text-[13px] font-semibold text-fg/90">
        {t("judge.where")}
      </h3>
      <div role="radiogroup" aria-labelledby="judge-where" className="grid grid-cols-2 gap-2 @max-[28rem]/settings:grid-cols-1">
        {destinations.map((d, i) => {
          const name = t(`judge.name_${d.id}` as "judge.name_own");
          return (
            <button
              key={d.id}
              ref={(el) => {
                refs.current[i] = el;
              }}
              type="button"
              role="radio"
              aria-checked={d.id === value}
              tabIndex={i === current ? 0 : -1}
              onClick={() => pick(i)}
              onKeyDown={onKeyDown}
              className={`flex flex-col items-start gap-0.5 rounded-lg border px-3 py-2 text-left outline-none focus-visible:ring-2 focus-visible:ring-accent/60 ${d.id === value ? "border-accent/70 bg-sidebar-accent" : "border-line-strong/70 bg-card/50 hover:bg-white/5"}`}
            >
              <span className="text-[13px] font-medium">{name}</span>
              <span className="text-xs text-muted-fg">{t(`judge.sub_${d.id}` as "judge.sub_own")}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

// Any model may be written; the suggestions are the engine's.
function Model({ info, model, revision, onChange }: { info: DestinationInfo; model: string; revision: number; onChange: (model: string) => void }) {
  const t = useT();
  return (
    <div>
      <SettingsRow title={t("judge.model")}>
        <TextInput value={model} revision={revision} mono onSave={onChange} />
      </SettingsRow>
      {info.models.length > 0 && (
        <div role="group" aria-label={t("judge.suggestions")} className="flex flex-wrap justify-end gap-1.5 px-4 pb-3 @max-[28rem]/settings:justify-start">
          {info.models.map((m) => (
            <button key={m.id} type="button" aria-pressed={m.id === model} onClick={() => m.id !== model && onChange(m.id)} className="max-w-full rounded-full border border-line-strong px-2 py-0.5 font-mono text-2xs break-all hover:bg-white/8 aria-pressed:border-accent/70">
              {m.id}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

// Write only: the field is read once, emptied and gone; nothing reads a key
// back, and an error that echoes it is shown without it.
type KeyProps = { folder: string; info: DestinationInfo; server: string; saved: boolean; editing: boolean; setEditing: (on: boolean) => void; onState: (s: JudgeState) => void; onFail: (err: unknown) => string };

function Key({ folder, info, server, saved, editing, setEditing, onState, onFail }: KeyProps) {
  const t = useT();
  const [error, setError] = useState("");
  const field = useRef<HTMLInputElement>(null);
  const run = async (work: () => Promise<JudgeState>, key?: string) => {
    setError("");
    try {
      onState(await work());
    } catch (err) {
      const text = onFail(err);
      setError(key ? text.split(key).join("…") : text);
    }
  };
  const save = () => {
    const key = field.current?.value.trim();
    if (!key) return;
    field.current!.value = "";
    setEditing(false);
    void run(() => judgeWindow.setKey(folder, info.id, key, info.address), key);
  };
  const name = t(`judge.name_${info.id}` as "judge.name_own");
  return (
    <div>
      <SettingsRow title={t("judge.key")} hint={server ? t("judge.server_key_hint", { server }) : undefined} badge={<StatusBadge tone={saved ? "ok" : info.keyRequired ? "warn" : "muted"}>{t(saved ? "judge.key_saved" : info.keyRequired ? "judge.key_missing" : "judge.key_optional")}</StatusBadge>}>
        {!editing && (
          <button type="button" onClick={() => setEditing(true)} className={button}>
            {t(saved ? "judge.key_change" : "judge.key_add")}
          </button>
        )}
        {!editing && saved && (
          <Press tone="quiet" onPress={() => void run(() => judgeWindow.removeKey(folder, info.id))}>{t("judge.key_remove")}</Press>
        )}
      </SettingsRow>
      {server && <p className="px-4 pb-3 text-xs text-muted-fg">{t("judge.server_shared", { server })}</p>}
      {editing && (
        <form
          className="flex flex-wrap items-center gap-2 px-4 pb-3"
          onSubmit={(e) => {
            e.preventDefault();
            save();
          }}
        >
          <input ref={field} type="password" autoFocus autoComplete="off" spellCheck={false} aria-label={t("judge.key_field", { name })} className="h-8 w-64 max-w-full rounded-md border border-line-strong bg-bg px-2.5 font-mono text-xs outline-none focus:border-accent/60" />
          <div className="flex gap-2">
            <button type="submit" className={button}>
              {t("judge.key_save")}
            </button>
            <button type="button" onClick={() => setEditing(false)} className={button}>
              {t("judge.cancel")}
            </button>
          </div>
        </form>
      )}
      {error && (
        <p role="alert" className="px-4 pb-3 text-[13px] break-words text-red-300 select-text">
          {t("judge.failed", { error })}
        </p>
      )}
    </div>
  );
}

function Price({ info, model }: { info: DestinationInfo; model: string }) {
  const t = useT();
  const price = info.models.find((m) => m.id === model)?.price;
  // Jev's price is told only where it is known: your own model and 9router charge what they charge.
  const jev = price === "jev" && (info.id === "openrouter" || info.id === "typesafe") ? (`judge.price_jev_${info.id}` as const) : null;
  return <p className="text-xs text-muted-fg">{t(jev ?? (price === "free" ? "judge.price_free" : "judge.price_unknown"))}</p>;
}

// orch's words for a failed test, each with what to do about it.
const TEST_FAILURES: Record<string, MessageKey> = {
  "refused the key": "judge.test_key",
  "no key": "judge.test_no_key",
  "over its quota or budget": "judge.test_quota",
  "service down": "judge.test_down",
  "timed out": "judge.test_timeout",
  "no endpoint for this model": "judge.test_endpoint",
  "this model does not answer questions": "judge.test_questions",
  "answered nonsense": "judge.test_nonsense",
  "address not allowed": "judge.test_address",
};

type TestProps = { folder: string; server: string; destination: string; model: string; address: string; disabled: boolean; onMoved: (err: unknown) => void };

function Test({ folder, server, destination, model, address, disabled, onMoved }: TestProps) {
  const t = useT();
  const [result, setResult] = useState<TestResult | { error: string } | "asking" | null>(null);
  const run = async () => {
    setResult("asking");
    try {
      setResult(await judgeWindow.test(folder, destination, model, address));
    } catch (err) {
      // The read that follows draws this block anew: the section says it.
      if (moved(err)) return onMoved(err);
      setResult({ error: reasonOf(err, server, t) });
    }
  };
  return (
    <div className="flex flex-col items-start gap-2 px-4 py-3 text-[13px]">
      <Press disabled={disabled || result === "asking"} onPress={() => void run()}>
        {t("judge.test")}
      </Press>
      {server && <p className="text-xs text-muted-fg">{t("judge.server_tests", { server })}</p>}
      <div role="status" className="space-y-1 break-words select-text">
        {result === "asking" ? (
          <p className="text-muted-fg">{t("judge.testing")}</p>
        ) : !result ? null : "error" in result ? (
          <p role="alert" className="text-red-300">
            {t("judge.test_error", { error: result.error })}
          </p>
        ) : result.failure ? (
          <p role="alert" className="text-red-300">
            {TEST_FAILURES[result.failure] ? t(TEST_FAILURES[result.failure], { who: t(`judge.name_${destination}` as "judge.name_own") }) : noAnswer(result.failure)}
          </p>
        ) : (
          <ul aria-label={t("judge.test_answers")} className="space-y-1">
            {result.answers.map((a, i) => (
              <li key={i} className="flex flex-wrap gap-x-3">
                <span>{a.id === "met" ? t("judge.example_met") : a.id === "tests" ? t("judge.example_tests") : a.text}</span>
                <span className="font-medium">{answerText(a.answer, a.p)}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}

// Plain http to another computer: anyone on the way can read it.
function inClear(address: string) {
  try {
    const { protocol, hostname } = new URL(address);
    return protocol === "http:" && !/^(localhost|.+\.localhost|127(\.\d+){3}|\[::1\])$/.test(hostname);
  } catch {
    return false;
  }
}

// What turning it on approves, as it is on screen.
function Consent({ shown, server, busy, onApprove, onCancel }: { shown: Shown; server: string; busy: boolean; onApprove: (shown: Shown) => void; onCancel: () => void }) {
  const t = useT();
  const receiver = useReceiver();
  const [settled, setSettled] = useState(false);
  useEffect(() => {
    setSettled(false);
    const timer = setTimeout(() => setSettled(true), SETTLE);
    return () => clearTimeout(timer);
  }, [shown.destination, shown.model, shown.address]);
  return (
    <div role="group" aria-label={t("judge.approve")} className="flex flex-col items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-[13px]">
      <p className="max-w-full [overflow-wrap:anywhere] select-text">{shown.destination === "9router" ? t("judge.consent_9router", { address: shown.address, model: shown.model }) : t("judge.consent", { destination: receiver(shown.destination, shown.model), address: shown.address, model: shown.model })}</p>
      {server && <p className="font-medium">{t("judge.server_sends", { server })}</p>}
      {inClear(shown.address) && <p className="font-medium text-amber-300">{t("judge.consent_clear")}</p>}
      <p className="text-xs break-all text-muted-fg select-text">{t("judge.folder", { folder: placeText(shown.folder) })}</p>
      <p className="text-xs break-all text-muted-fg select-text">{t("judge.origin", { origin: shown.origin || t("judge.no_origin") })}</p>
      <div className="flex flex-wrap gap-2">
        <Press tone="primary" disabled={busy || !settled} onPress={() => onApprove(shown)}>
          {t("judge.approve")}
        </Press>
        <button type="button" onClick={onCancel} className={button}>
          {t("judge.cancel")}
        </button>
      </div>
    </div>
  );
}
