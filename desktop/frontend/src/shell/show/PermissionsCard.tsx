import { useEffect, useRef, useState } from "react";
import { grant, readPermissions, rulesKey, type Group, type Perms } from "../../claudePerms";
import { errorText } from "../../coded";
import { useT } from "../../i18n";
import { Groups, primary, ProblemLine, type Part } from "../perms/parts";
import { RefusalBox } from "../perms/RefusalBox";
import { inFilesOf, isHeld, level } from "../perms/rows";
import { useShowActions } from "./actions";
import type { BodyProps } from "./bodies";

// A group with rules of more than one risk is two entries, so that one box
// never ticks what orch does not recommend.
function split(g: Group, inFiles: ReadonlySet<string>): Part[] {
  const sure = g.rules.filter((r) => level(r.risk) === 0 && g.id !== "revoked" && !isHeld(r, inFiles.has(r.rule)));
  const rest = g.rules.filter((r) => !sure.includes(r));
  const risk = rest.some((r) => level(r.risk) === 2) ? "risky" : "decide";
  return [...(sure.length ? [{ ...g, risk: "recommended" as const, rules: sure }] : []), ...(rest.length ? [{ ...g, key: `${g.id}:rest`, risk: risk as Group["risk"], rules: rest }] : [])];
}

// The Permissions component: the agent only asks for it. What it shows is read
// from orch by the window, never taken from the agent's payload beyond which
// task to look at, and only the person's click allows.
export function PermissionsCard({ shown }: BodyProps) {
  const t = useT();
  const { project, root, blocked } = useShowActions();
  const [perms, setPerms] = useState<Perms | null | undefined>(undefined);
  const [flipped, setFlipped] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const running = useRef(false);
  const task = (shown.data as { task?: unknown }).task;

  useEffect(() => {
    let live = true;
    void (project ? readPermissions(project) : Promise.resolve(null)).then((p) => live && setPerms(p));
    return () => {
      live = false;
    };
  }, [project]);

  if (perms === undefined) return <p className="text-muted-fg">{t("perms.chat.loading")}</p>;
  if (perms === null) return <p className="text-muted-fg">{t("perms.chat.unavailable")}</p>;

  // A server's chat that is offline writes nothing: say so instead.
  const guard = () => {
    if (!blocked) return true;
    setError(blocked);
    return false;
  };
  // A task already queued with everything it asked for has nothing to press.
  const notices = perms.tasks.filter(
    (n) => (typeof task !== "string" || n.task_id === task) && (n.status === "blocked" || !n.grantable || n.rules.some((r) => !r.granted)),
  );
  if (notices.length) {
    return (
      <div className="space-y-2">
        {notices.map((n) => (
          <div key={n.task_id} className="space-y-1">
            <p className="font-mono text-2xs text-muted-fg">{n.task_id}</p>
            <RefusalBox project={project} root={root} notice={n} problem={perms.problem} groups={perms.groups} guard={guard} />
          </div>
        ))}
        {error && <p role="alert">{error}</p>}
      </div>
    );
  }
  if (!perms.uses_claude || !perms.groups.length) return <p className="text-muted-fg">{t("perms.chat.none")}</p>;

  const inFiles = inFilesOf(perms);
  const parts = perms.groups.flatMap((g) => split(g, inFiles));
  const id = (g: Part) => g.key ?? g.id;
  // Only what orch recommends comes ticked.
  const checked = (g: Part) => (level(g.risk) === 0) !== flipped.has(id(g));
  const chosen = parts.filter(checked).flatMap((g) => g.rules);
  const key = (groups: readonly Group[]) => groups.map((g) => `${g.id}:${rulesKey(g.rules)}:${g.rules.map((r) => r.risk).join()}`).join(" ");
  const allow = async () => {
    if (running.current || !guard()) return;
    running.current = true;
    setBusy(true);
    setError("");
    setStale(false);
    try {
      const fresh = await readPermissions(project);
      if (fresh && key(fresh.groups) !== key(perms.groups)) {
        setPerms(fresh);
        setStale(true);
        return;
      }
      await grant(root, chosen);
      setPerms((await readPermissions(project)) ?? perms);
    } catch (err) {
      setError(t("perms.failed", { error: errorText(err) }));
    } finally {
      running.current = false;
      setBusy(false);
    }
  };
  const { problem } = perms;
  return (
    <div className="space-y-2">
      <Groups
        groups={parts}
        inFiles={inFiles}
        checked={checked}
        disabled={busy}
        onToggle={(g) =>
          setFlipped((s) => {
            const next = new Set(s);
            if (!next.delete(id(g))) next.add(id(g));
            return next;
          })
        }
      />
      {problem && <ProblemLine problem={problem} />}
      {perms.settings_tracked && <p className="text-muted-fg">{t("perms.tracked")}</p>}
      {stale && <p role="status">{t("perms.changed")}</p>}
      {error && (
        <p role="alert" className="break-words text-red-300">
          {error}
        </p>
      )}
      <button type="button" disabled={busy || !!problem || chosen.length === 0} onClick={() => void allow()} className={primary}>
        {busy ? t("perms.working") : t("perms.chat.allow")}
      </button>
    </div>
  );
}
