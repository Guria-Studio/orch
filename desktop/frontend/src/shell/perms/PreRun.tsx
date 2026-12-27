import { useCallback, useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import { grant, readPermissions, reloadPermissions, rulesKey, usePermissions, type Group, type Perms } from "../../claudePerms";
import { errorText } from "../../coded";
import { useT } from "../../i18n";
import { button, Groups, primary, ProblemLine } from "./parts";
import { Unapproved } from "./Unapproved";

// Before a run: when claude agents would miss a permission, one card with what
// is missing in groups, asked between the person's Start and the run. A run is
// never held back by a read that fails or takes more than a moment.

const WAIT_MS = 1500;

const key = (groups: readonly Group[]) => groups.map((g) => `${g.id}:${rulesKey(g.rules)}`).join(" ");

/** gate answers whether to start the run: true at once with no project to read; card is what to draw meanwhile. */
export function usePreRun(root: string, base: string | undefined) {
  const [perms, setPerms] = useState<Perms | null>(null);
  const resolve = useRef<((go: boolean) => void) | null>(null);
  const answer = useCallback((go: boolean) => {
    const r = resolve.current;
    resolve.current = null;
    setPerms(null);
    r?.(go);
  }, []);
  const shown = useRef<string | null>(null); // the panel's root now, null once it is gone
  useLayoutEffect(() => {
    shown.current = root;
    return () => {
      shown.current = null;
      answer(false);
    };
  }, [root, answer]);
  const gate = useCallback((): true | Promise<boolean> => {
    if (!base) return true;
    return readPermissions(base, WAIT_MS).then((read) => {
      // With nothing to ask, the run starts even if the panel is gone by now.
      if (!read?.uses_claude || !read.groups.length) return true;
      if (shown.current !== root) return false;
      return new Promise<boolean>((r) => {
        resolve.current = r;
        setPerms(read);
      });
    });
  }, [root, base]);
  // What was found in the project and not approved is listed with no run asked for.
  const project = usePermissions(base ?? "", "");
  useEffect(() => {
    if (base) void reloadPermissions(base);
  }, [base]);
  const card =
    perms && base ? (
      <PreRunCard root={root} base={base} perms={perms} onChange={setPerms} onAnswer={answer} />
    ) : base && project?.uses_claude && project.unapproved.length ? (
      <div className="mt-2">
        <Unapproved root={root} base={base} perms={project} />
      </div>
    ) : null;
  return { gate, card };
}

function PreRunCard({ root, base, perms, onChange, onAnswer }: { root: string; base: string; perms: Perms; onChange: (p: Perms) => void; onAnswer: (go: boolean) => void }) {
  const t = useT();
  const [flipped, setFlipped] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const running = useRef(false);
  const cancel = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => cancel.current?.focus(), []); // Enter allows nothing
  const checked = (g: Group) => g.checked !== flipped.has(g.id);
  const chosen = perms.groups.filter(checked).flatMap((g) => g.rules);

  const allow = async () => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError("");
    setStale(false);
    try {
      // What is granted is what was shown: a list that changed is shown first.
      const fresh = await readPermissions(base, WAIT_MS);
      if (fresh && key(fresh.groups) !== key(perms.groups)) {
        if (!fresh.groups.length) return onAnswer(true);
        onChange(fresh);
        setStale(true);
        return;
      }
      await grant(root, chosen);
      void reloadPermissions(base);
      onAnswer(true);
    } catch (err) {
      setError(t("perms.failed", { error: errorText(err) }));
    } finally {
      running.current = false;
      setBusy(false);
    }
  };
  const skip = () => {
    if (running.current) return;
    onAnswer(true);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape" && !running.current) {
      e.preventDefault();
      onAnswer(false);
    }
  };
  const { problem } = perms;
  return (
    <div role="dialog" aria-labelledby="perms-run-title" aria-describedby="perms-run-body" onKeyDown={onKeyDown} className="mt-2 flex flex-col gap-2 rounded border border-accent/60 bg-accent/10 px-3 py-2">
      <h4 id="perms-run-title" className="font-medium">
        {t("perms.run.title")}
      </h4>
      <p id="perms-run-body" className="text-muted-fg">
        {t("perms.run.body")}
      </p>
      <div tabIndex={0} className="max-h-[40vh] overflow-auto">
        <Groups
          groups={perms.groups}
          checked={checked}
          disabled={busy}
          onToggle={(g) =>
            setFlipped((s) => {
              const next = new Set(s);
              if (!next.delete(g.id)) next.add(g.id);
              return next;
            })
          }
        />
      </div>
      <Unapproved root={root} base={base} perms={perms} onRead={onChange} />
      {problem && !perms.unapproved.length && <ProblemLine problem={problem} />}
      {stale && <p role="status">{t("perms.changed")}</p>}
      {error && (
        <p role="alert" className="break-words text-red-300">
          {error}
        </p>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        <button ref={cancel} type="button" disabled={busy} onClick={() => onAnswer(false)} className={button}>
          {t("perms.run.cancel")}
        </button>
        <button type="button" disabled={busy} onClick={skip} className={button}>
          {t("perms.run.skip")}
        </button>
        <button type="button" disabled={busy || !!problem || chosen.length === 0} onClick={() => void allow()} className={primary}>
          {busy ? t("perms.working") : t("perms.run.allow")}
        </button>
      </div>
    </div>
  );
}
