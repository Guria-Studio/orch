import { lazy, Suspense, useEffect, useState, type ReactNode } from "react";
import type { Absence } from "../absence";
import { AlertTriangle, CirclePause, CircleX, Clock, Hourglass, MessageCircleQuestion, Play, Repeat, Server, Sparkles, Unplug } from "lucide-react";
import { ago, canInitOrch, projectBase, type Workspace } from "../api";
import type { Conversation } from "../chat";
import type { CiResponse } from "../delivery";
import { serverDownDetail } from "../attention";
import { attentionHidden, engine, forge, homeConversations, needsAttention, quotaChips, unfinishedRuns, workingNow, type Attention, type Engine, type Now, type ProjectNow } from "../home";
import { shownModel } from "../handover";
import { useT } from "../i18n";
import { ModelName } from "./bits";
import { ErrorBoundary } from "./ErrorBoundary";
import { hostTone, needsAnswer, type HostTone, type ServerInfo } from "../servers";
import { mergeQuotas, type Quota } from "./Usage";
import { until } from "./usageRings";
import { cliName } from "./usageSpend";
import { STATE } from "../stateColors";

// Out of the main bundle: it shows only after an absence.
const AwayCard = lazy(() => import("./Away").then((m) => ({ default: m.AwayCard })));

// The home screen, an IDE's welcome page for the work: each folder's status
// (is orch running it, where its PRs go), the provider quota once, what needs
// a person across projects, the agents at work, the conversations, and the
// two things to do next. Every figure is the dashboard API's, served
// in-process under /p/<project>/api; the logic is in home.ts.

type Props = {
  workspaces: Workspace[];
  conversations: Conversation[];
  chatOrder: string[];
  onInit: (root: string) => void;
  onOpenFolder: (root: string) => void;
  onOpenTask: (project: string, task: string) => void; // project: its projectBase
  onOpenChat: (id: string) => void;
  absence?: Absence | null; // the card of what happened while away (absence.ts)
  onDismissAway?: () => void;
  // The saved servers, with a Connect for an offline one; their management
  // lives in Settings > Servers (onManageServers, onAddServer opens its add
  // dialog).
  servers?: ServerInfo[];
  onConnectServer?: (id: string) => void;
  onManageServers?: () => void;
  onAddServer?: () => void;
};

// One read of <base>/api/<path> per project, every `every` ms, keyed by its
// base (projectBase: /p/<id> here, /r/<sid>/p/<id> on a server). A project
// absent from the map has not answered yet; null, its read failed.
function usePerProject<T>(bases: string[], path: string, every: number): Record<string, T | null> {
  const [data, setData] = useState<Record<string, T | null>>({});
  const key = bases.join("\n");
  useEffect(() => {
    let live = true;
    const read = async () => {
      const entries = await Promise.all(
        key
          .split("\n")
          .filter(Boolean)
          .map(async (base): Promise<[string, T | null]> => {
            try {
              const res = await fetch(`${base}/api/${path}`);
              return [base, res.ok ? ((await res.json()) as T) : null];
            } catch {
              return [base, null];
            }
          }),
      );
      if (live) setData(Object.fromEntries(entries));
    };
    void read();
    const timer = window.setInterval(read, every);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [key, path, every]);
  return data;
}

const h2 = "mb-1.5 text-xs font-medium text-muted-fg";
// A list's rows share its columns: the icon, the project and the task as wide as
// the longest of them, and one block of text with all the room left. In a narrow
// window the block goes to a second line, which so starts under the project's
// name; what still does not fit is shortened, with its full text on hover.
const rows = "@container grid grid-cols-[auto_fit-content(6rem)_fit-content(4rem)_minmax(0,1fr)] gap-x-2";
const track = "col-span-full grid grid-cols-subgrid";
const row = `${track} min-h-7 w-full items-center rounded-md px-2 py-1 text-left hover:bg-white/5`;
const rowText = "col-span-3 grid min-w-0 grid-cols-subgrid items-center";
const rowBlock = "flex min-w-0 items-center gap-2 @max-[340px]:col-span-3";
const pctColor = (pct: number) => (pct >= 90 ? "text-red-400" : pct >= 70 ? "text-yellow-400" : "text-fg");

// ponytail: polls /api/now every 10 s and /api/ci and /api/quota every
// minute, like the other panels; the events stream would make it live.
export function Home(props: Props) {
  const t = useT();
  const { workspaces } = props;
  const bases = workspaces.flatMap((w) => (w.project ? [projectBase(w.project)] : []));
  const nows = usePerProject<Now>(bases, "now", 10_000);
  const cis = usePerProject<CiResponse>(bases, "ci", 60_000);
  // The quota is this Mac's CLIs': a server's projects say their server's.
  const quotas = usePerProject<{ providers?: Quota[] }>(
    workspaces.flatMap((w) => (w.project && !w.project.server ? [projectBase(w.project)] : [])),
    "quota",
    60_000,
  );

  const list: ProjectNow[] = workspaces.flatMap((w) => (w.project ? [{ project: w.project, now: nows[projectBase(w.project)] ?? null }] : []));
  const attention = needsAttention(list);
  const working = workingNow(list);
  const hidden = attentionHidden(list);
  const unfinished = unfinishedRuns(list);
  const chips = quotaChips(mergeQuotas(Object.values(quotas).map((q) => q?.providers ?? []), Date.now()));
  const chats = homeConversations(props.conversations, props.chatOrder);
  // Who works on a task, which try and since when.
  const meta = (d: (typeof working)[number]) =>
    [cliName(d.provider), d.maxAttempts > 0 ? t("home.working.attempt", { n: d.attempt, max: d.maxAttempts }) : t("home.working.attempt_plain", { n: d.attempt }), ago(d.startedAt)].filter(Boolean).join(" · ");

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex max-w-3xl flex-col gap-6 px-6 py-8 text-[13px]">
        {props.absence && (
          <ErrorBoundary fallback={() => null}>
            <Suspense fallback={null}>
              <AwayCard absence={props.absence} workspaces={workspaces} onOpenTask={props.onOpenTask} onDismiss={() => props.onDismissAway?.()} />
            </Suspense>
          </ErrorBoundary>
        )}

        <section aria-label={t("home.folders")}>
          <ul className="divide-y divide-line rounded-lg border border-line bg-card">
            {workspaces.map((w) => (
              <li key={w.root} className="flex min-h-8 flex-wrap items-center gap-x-3 px-3 py-1">
                <button type="button" onClick={() => props.onOpenFolder(w.root)} title={t("home.open_tasks", { name: w.name })} className="w-40 max-w-full truncate text-left font-medium hover:underline">
                  {w.name}
                </button>
                {w.project ? (
                  <FolderStatus loaded={projectBase(w.project) in nows} state={engine(nows[projectBase(w.project)] ?? null)} ci={cis[projectBase(w.project)]} />
                ) : (
                  <>
                    <span className="shrink-0 whitespace-nowrap text-muted-fg">○ {canInitOrch(w) ? t("home.no_orch") : t("home.unavailable")}</span>
                    {canInitOrch(w) ? (
                      <button type="button" onClick={() => props.onInit(w.root)} className="flex items-center gap-1 text-2xs text-accent-soft/80 hover:text-accent-soft">
                        <Sparkles className="size-3" /> {t("tasks.set_up_here")}
                      </button>
                    ) : (
                      w.reason && (
                        <span className="min-w-0 truncate text-2xs text-muted-fg/70 select-text" title={w.reason}>
                          {w.reason}
                        </span>
                      )
                    )}
                  </>
                )}
              </li>
            ))}
          </ul>
          {chips.length > 0 && (
            <p className="mt-1.5 flex flex-wrap gap-x-4 px-3 text-xs text-muted-fg" aria-label={t("home.quota")}>
              {chips.map((c) => (
                <span key={c.backend} className="tabular-nums">
                  <span className="text-fg/80">{cliName(c.backend)}</span>
                  {c.windows.map((w, i) => (
                    <span key={w.window}>
                      {i > 0 ? " ·" : ""} {t(w.window === "five_hour" ? "usage.kind.five_hour" : "usage.kind.week")} <span className={pctColor(w.pct)}>{w.pct}%</span>
                    </span>
                  ))}
                  {c.disabled && <span className="text-yellow-400"> · {t("home.quota.paused")}</span>}
                </span>
              ))}
            </p>
          )}
        </section>

        {props.servers && (
          <HomeServers
            servers={props.servers}
            onConnect={(id) => props.onConnectServer?.(id)}
            onManage={() => props.onManageServers?.()}
            onAdd={() => props.onAddServer?.()}
          />
        )}

        <section>
          <h2 className={h2}>{t("home.attention.title")}</h2>
          {attention.length === 0 && unfinished.length > 0 ? (
            unfinished.map((p) => (
              <p key={p.root} className="px-2 text-muted-fg/80">
                <span className="text-fg">{p.project_name || p.project_id}</span> · {t("home.attention.run_unfinished")}
              </p>
            ))
          ) : attention.length === 0 ? (
            <p className="px-2 text-muted-fg/80">{t("home.attention.none")}</p>
          ) : (
            <ul className={rows}>
              {attention.map((a) => (
                <li key={`${a.projectBase}/${a.taskId}/${a.kind}/${a.detail}`} className={track}>
                  <button type="button" onClick={() => (a.taskId ? props.onOpenTask(a.projectBase, a.taskId) : props.onOpenFolder(a.projectRoot))} className={row} title={a.title}>
                    <AttentionIcon kind={a.kind} />
                    <span className={rowText}>
                      <Where project={a.projectName} task={a.taskId} />
                      <span className={rowBlock}>
                        <AttentionText a={a} />
                        <span className="min-w-6 flex-1 basis-0 truncate text-muted-fg/70">{a.title}</span>
                      </span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
          {hidden > 0 && <p className="px-2 text-xs text-muted-fg/80">{t("home.attention.more", { n: hidden })}</p>}
        </section>

        <section>
          <h2 className={h2}>{t("home.working.title")}</h2>
          {working.length === 0 ? (
            <p className="px-2 text-muted-fg/80">{t("home.working.none")}</p>
          ) : (
            <ul className={rows}>
              {working.map((d) => (
                <li key={`${d.projectBase}/${d.taskId}`} className={track}>
                  <button type="button" onClick={() => props.onOpenTask(d.projectBase, d.taskId)} className={row}>
                    <Play className={`size-3.5 shrink-0 ${STATE["in-progress"].text}`} />
                    <span className={rowText}>
                      <Where project={d.projectName} task={d.taskId} />
                      {/* Who and since when takes a line more rather than lose its end. */}
                      <span className={`${rowBlock} flex-wrap`}>
                        <span className="min-w-12 flex-1 basis-0 truncate" title={d.title}>{d.title}</span>
                        {shownModel(d).note && <ModelName task={d} className="max-w-28 shrink-0 font-mono text-3xs text-muted-fg" />}
                        <span className="max-w-full truncate text-xs text-muted-fg tabular-nums" title={meta(d)}>{meta(d)}</span>
                      </span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </section>

        <section className="flex flex-wrap items-center gap-2">
          <h2 className="mr-1 text-xs font-medium text-muted-fg">{t("home.conversations.title")}</h2>
          {chats.length === 0 ? (
            <span className="text-muted-fg/80">{t("home.conversations.none")}</span>
          ) : (
            chats.map((c) => (
              <button
                key={c.id}
                type="button"
                onClick={() => props.onOpenChat(c.id)}
                title={c.title || t("shell.tab.new_conversation")}
                className="inline-flex min-w-0 max-w-max flex-[1_1_9rem] items-center gap-1.5 rounded-full border border-line px-2.5 py-0.5 text-xs hover:bg-white/5"
              >
                <span className={`size-1.5 shrink-0 rounded-full ${c.busy ? `animate-pulse ${STATE["in-progress"].dot}` : "bg-accent-soft/60"}`} />
                <span className="truncate">{c.title || t("shell.tab.new_conversation")}</span>
              </button>
            ))
          )}
        </section>

        {/* the actions live in the sidebar (new conversation up top, + on
            Projects, Settings below); the home only reminds their keys */}
        <p className="flex flex-wrap items-center gap-x-4 gap-y-1 border-t border-line pt-4 text-xs text-muted-fg">
          {(
            [
              ["⌘N", "home.hint.new"],
              ["⌘O", "home.hint.add"],
              ["⌘K", "home.hint.search"],
              ["⌘,", "home.hint.settings"],
            ] as const
          ).map(([keys, label]) => (
            <span key={keys}>
              <Keys>{keys}</Keys> {t(label)}
            </span>
          ))}
        </p>
      </div>
    </div>
  );
}

const SERVER_DOT: Record<HostTone, string> = { online: "bg-emerald-500", connecting: "animate-pulse bg-amber-500", offline: "bg-neutral-500" };

// The servers, compact: each one's status and a Connect when it is offline,
// a Review when it waits for an answer (an approval, an update) that only
// Settings > Servers shows in full. With none saved, one quiet entry that
// opens the add dialog there.
export function HomeServers({ servers, onConnect, onManage, onAdd }: { servers: ServerInfo[]; onConnect: (id: string) => void; onManage: () => void; onAdd: () => void }) {
  const t = useT();
  const link = "whitespace-nowrap rounded px-1.5 py-0.5 text-xs text-muted-fg hover:bg-white/5 hover:text-fg";
  if (servers.length === 0) {
    return (
      <section aria-label={t("home.servers.title")}>
        <button type="button" onClick={onAdd} className="flex items-center gap-1.5 px-2 text-xs text-muted-fg/80 hover:text-fg">
          <Server className="size-3.5" strokeWidth={1.75} /> {t("home.servers.connect_first")}
        </button>
      </section>
    );
  }
  return (
    <section aria-label={t("home.servers.title")}>
      <div className="mb-1.5 flex flex-wrap items-center gap-1">
        <h2 className="mr-auto text-xs font-medium text-muted-fg">{t("home.servers.title")}</h2>
        {/* Together, so that neither is left alone on a line of its own. */}
        <div className="ml-auto flex flex-wrap justify-end gap-1">
          <button type="button" onClick={onAdd} className={link}>
            {t("remote.servers.add")}
          </button>
          <button type="button" onClick={onManage} className={link}>
            {t("home.servers.manage")}
          </button>
        </div>
      </div>
      <ul className="divide-y divide-line rounded-lg border border-line bg-card">
        {servers.map((s) => {
          const name = s.name || s.target;
          const state = t(`remote.servers.state.${s.state}` as never);
          return (
            <li key={s.id} className="flex min-h-8 flex-wrap items-center gap-x-3 px-3 py-1">
              <span className={`size-1.5 shrink-0 rounded-full ${SERVER_DOT[hostTone(s.state)]}`} aria-hidden />
              {/* Name and state wrap together, so a second line starts under the name. */}
              <span className="flex min-w-0 flex-1 basis-40 flex-wrap items-center gap-x-3">
                <span className="w-40 max-w-full truncate font-medium" title={`${name} · ${s.target}`}>
                  {name}
                </span>
                <span className="text-muted-fg">
                  {state}
                  {needsAnswer(s) && <span className="text-amber-300"> · {t("home.servers.waiting")}</span>}
                </span>
              </span>
              <span className="ml-auto flex shrink-0 gap-1">
                {needsAnswer(s) && (
                  <button type="button" onClick={onManage} className={link}>
                    {t("home.servers.review")}
                  </button>
                )}
                {s.state === "offline" && (
                  <button type="button" onClick={() => onConnect(s.id)} aria-label={t("remote.host.connect", { server: name })} className={link}>
                    {t("remote.servers.connect")}
                  </button>
                )}
              </span>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

// A shortcut, quieter than bits.Kbd: the home's hints are one muted line.
const Keys = ({ children }: { children: ReactNode }) => <kbd className="font-sans text-2xs">{children}</kbd>;

const Where = ({ project, task }: { project: string; task: string }) => (
  <>
    <span className="truncate text-muted-fg" title={project}>{project}</span>
    <span className="truncate font-mono text-2xs text-muted-fg">{task}</span>
  </>
);

function FolderStatus({ loaded, state, ci }: { loaded: boolean; state: Engine | null; ci: CiResponse | null | undefined }) {
  const t = useT();
  const f = forge(ci?.config);
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-1.5 text-muted-fg">
      {state === null ? (
        <span>{loaded ? t("home.engine.unknown") : t("home.engine.reading")}</span>
      ) : state.running ? (
        <span className="whitespace-nowrap text-fg">
          <span aria-hidden className={STATE["in-progress"].text}>●</span> {t("home.engine.running")}
          {state.max > 0 && <span className="text-muted-fg tabular-nums"> {t("home.engine.slots", { used: state.used, max: state.max })}</span>}
        </span>
      ) : (
        <span>○ {t("home.engine.idle")}</span>
      )}
      {f && (
        <span className="min-w-0 truncate" title={[f.local ? t("home.forge.local") : f.name, f.host].filter(Boolean).join(" ")}>
          · {f.local ? t("home.forge.local") : f.name}
          {f.host && <span className="text-muted-fg/70"> {f.host}</span>}
        </span>
      )}
    </span>
  );
}

function AttentionIcon({ kind }: { kind: Attention["kind"] }) {
  const cls = "size-3.5 shrink-0";
  if (kind === "ci") return <AlertTriangle className={`${cls} text-red-400`} />;
  if (kind === "blocked") return <CirclePause className={`${cls} text-red-400`} />;
  if (kind === "stalled") return <Hourglass className={`${cls} text-yellow-400`} />;
  if (kind === "looping") return <Repeat className={`${cls} text-yellow-400`} />;
  if (kind === "question") return <MessageCircleQuestion className={`${cls} text-yellow-400`} />;
  if (kind === "server_down") return <Unplug className={`${cls} text-red-400`} />;
  if (kind === "run_died") return <CircleX className={`${cls} text-red-400`} />;
  if (kind === "other") return <AlertTriangle className={`${cls} text-muted-fg`} />;
  return <Clock className={`${cls} text-muted-fg`} />;
}

function AttentionText({ a }: { a: Attention }) {
  const t = useT();
  let text: string;
  if (a.kind === "ci") text = t("home.attention.ci");
  else if (a.kind === "stalled" || a.kind === "looping" || a.kind === "question" || a.kind === "server_down" || a.kind === "run_died" || a.kind === "other") text = t(`home.attention.${a.kind}`);
  else if (a.kind === "blocked") text = a.detail ? t("home.attention.blocked", { reason: a.detail }) : t("home.attention.blocked_plain");
  else {
    const reset = a.resetAt ? Date.parse(a.resetAt) : NaN;
    const provider = cliName(a.detail);
    if (!a.detail) text = t("home.attention.budget_unknown");
    else text = Number.isNaN(reset) ? t("home.attention.budget_plain", { provider }) : t("home.attention.budget", { provider, time: until(reset / 1000, Date.now()) });
  }
  return (
    <span className="min-w-0 truncate" title={a.kind === "server_down" ? serverDownDetail(a.detail, t) : text}>
      {text}
    </span>
  );
}
