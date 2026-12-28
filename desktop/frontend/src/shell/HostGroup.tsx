import { useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { ago } from "../api";
import { useT } from "../i18n";
import { hostTone, type HostTone } from "../servers";
import type { HostGroupModel } from "../sidebarModel";

// One host's projects under a header: "This Mac" or a server, with its fold
// chevron and, for a server, the status dot and Connect (docs/arch/005 C12).
// F13.2 adds the project count; F14.5 the "Last known" dimming.
export function HostGroup({
  group,
  folded,
  onToggle,
  onConnect,
  children,
}: {
  group: HostGroupModel;
  folded: boolean;
  onToggle: () => void;
  onConnect?: () => void;
  children?: ReactNode;
}) {
  const t = useT();
  const when = group.since ? ago(group.since) : "";
  const note = t("projects.stale.note", { since: when });
  return (
    <div className={`mb-1${group.stale ? " opacity-60" : ""}`} role="group" aria-label={group.label} data-stale={group.stale ? "" : undefined}>
      <div data-row={`host:${group.host}`} tabIndex={-1} aria-expanded={!folded} className="flex h-6 items-center gap-1.5 px-1 text-2xs font-semibold uppercase tracking-wide text-muted-fg/70">
        <button
          type="button"
          data-row-toggle
          tabIndex={-1}
          aria-label={t(folded ? "shell.sidebar.unfold" : "shell.sidebar.fold", { name: group.label })}
          aria-expanded={!folded}
          title={t(folded ? "shell.sidebar.unfold" : "shell.sidebar.fold", { name: group.label })}
          onClick={onToggle}
          className="flex h-full items-center gap-1 rounded hover:text-fg focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        >
          {folded ? <ChevronRight className="size-3 shrink-0" /> : <ChevronDown className="size-3 shrink-0" />}
          <span className="truncate">{group.label}</span>
          <span className="font-normal tabular-nums" title={t("projects.count", { count: group.projects.length })}>
            {group.projects.length}
          </span>
        </button>
        {group.host !== "local" && <HostStatus label={group.label} state={group.state} onConnect={onConnect} />}
        {group.stale && group.since && (
          <span data-stale-note title={note} className="ml-auto truncate font-normal normal-case tracking-normal">
            <span aria-hidden>{note}</span>
            <span className="sr-only">{t("projects.stale.label", { since: when, server: group.label })}</span>
          </span>
        )}
      </div>
      {!folded && children}
    </div>
  );
}

const HOST_DOT: Record<HostTone, string> = { online: "bg-emerald-500", connecting: "animate-pulse bg-amber-500", offline: "bg-neutral-500/60" };

// A server's status dot beside its name. An offline one's dot is a button that
// offers Connect; the other states only say themselves.
function HostStatus({ label, state, onConnect }: { label: string; state: string | undefined; onConnect?: () => void }) {
  const t = useT();
  const [asking, setAsking] = useState(false);
  const tone = hostTone(state);
  const status = t("remote.host.status", { server: label, state: t(`remote.servers.state.${state ?? "offline"}` as never) });
  const dot = <span className={`size-1.5 shrink-0 rounded-full ${HOST_DOT[tone]}`} aria-hidden />;
  if (tone !== "offline" || !onConnect) {
    return (
      <span role="img" aria-label={status} title={status} className="flex items-center">
        {dot}
      </span>
    );
  }
  return (
    <>
      <button type="button" aria-label={status} title={status} aria-expanded={asking} onClick={() => setAsking((v) => !v)} className="flex size-4 items-center justify-center rounded hover:bg-white/8">
        {dot}
      </button>
      {asking && (
        <button
          type="button"
          onClick={() => {
            setAsking(false);
            onConnect();
          }}
          className="ml-auto rounded px-1 text-2xs font-medium normal-case tracking-normal text-accent-soft hover:bg-white/8"
        >
          {t("remote.host.connect", { server: label })}
        </button>
      )}
    </>
  );
}
