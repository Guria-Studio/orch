import type { AgentCounters } from "../agentsPanel";
import { useT } from "../i18n";
import { STATE } from "../stateColors";

// One button: a filled circle and "N working", a triangle and "N waiting".
// Shape plus text, never colour alone; a counter at zero is hidden.
export function AgentsPanel({ counters, onOpen }: { counters: AgentCounters; onOpen: () => void }) {
  const t = useT();
  const { working, waiting } = counters;
  return (
    <button type="button" aria-label={t("agentsPanel.name", { working, waiting })} onClick={onOpen} className="flex items-center gap-3 text-xs">
      {working === 0 && waiting === 0 ? (
        <span>{t("agentsPanel.none")}</span>
      ) : (
        <>
          {working > 0 && (
            <span className="flex items-center gap-1">
              <svg aria-hidden="true" viewBox="0 0 8 8" className={`size-2 fill-current ${STATE["in-progress"].text}`}>
                <circle cx="4" cy="4" r="4" />
              </svg>
              {t("agentsPanel.working", { count: working })}
            </span>
          )}
          {waiting > 0 && (
            <span className="flex items-center gap-1">
              <svg aria-hidden="true" viewBox="0 0 8 8" className="size-2 fill-current">
                <polygon points="4,0 8,8 0,8" />
              </svg>
              {t("agentsPanel.waiting", { count: waiting })}
            </span>
          )}
        </>
      )}
    </button>
  );
}
