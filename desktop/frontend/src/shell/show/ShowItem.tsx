import { lazy, Suspense } from "react";
import { Bot, LoaderCircle } from "lucide-react";
import type { Item } from "../../chat";
import { useT, type MessageKey } from "../../i18n";
import { agentTitle, asOf, readShown, summary } from "../../show";
import { ErrorBoundary } from "../ErrorBoundary";

// The bodies (TanStack Table among them) live in one lazy chunk, out of the
// main bundle (D7, NFR-5; bundle.test.ts).
const Body = lazy(() => import("./bodies"));

// A component orch_show put in the chat: its frame (heading, the "as of"
// stamp, whose data it is) around a body drawn by the lazy chunk. Data the
// agent supplied carries the "Data from the agent" mark — a word and an icon,
// never colour alone — above the body, so it is never taken for orch's own
// figures (PRD FR-20, FR-21); an agent's Chart or Table title is the heading,
// as text. A component
// this window does not know, or a body that fails, shows the payload as text
// inside "Cannot show this component" (PRD FR-7); the thread goes on.
export function ShowItem({ item }: { item: Extract<Item, { kind: "show" }> }) {
  const t = useT();
  const shown = readShown(item.shown);
  if (!shown) return <Fallback raw={item.shown} />;
  const stamp = asOf(shown.at);
  const heading = agentTitle(shown) || t(`show.heading.${shown.component}` as MessageKey);
  return (
    <section aria-label={heading} className="rounded-lg border border-line bg-card/60 p-3 text-[13px]">
      <header className="mb-2 flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
        <h3 className="min-w-0 font-medium [overflow-wrap:anywhere]">{heading}</h3>
        {stamp && <span className="text-2xs text-muted-fg tabular-nums">{t("show.as_of", { time: stamp })}</span>}
      </header>
      {shown.source === "agent" && (
        <div role="note" className="mb-2 inline-flex items-center gap-1 rounded border border-line-strong px-1.5 py-0.5 text-2xs text-muted-fg">
          <Bot aria-hidden className="size-3" />
          <span>{t("show.from_agent")}</span>
        </div>
      )}
      <ErrorBoundary fallback={() => <FallbackText raw={item.shown} />}>
        <Suspense
          fallback={
            <div className="flex items-center gap-1.5 text-xs text-muted-fg">
              <LoaderCircle className="size-3.5 animate-spin" />
              {t("show.loading")}
            </div>
          }
        >
          <Body shown={shown} done={item.done} />
        </Suspense>
      </ErrorBoundary>
    </section>
  );
}

function Fallback({ raw }: { raw: unknown }) {
  return (
    <section className="rounded-lg border border-line bg-card/60 p-3 text-[13px]">
      <FallbackText raw={raw} />
    </section>
  );
}

// The payload as text, never as markup: what the agent got as its result
// says the same.
function FallbackText({ raw }: { raw: unknown }) {
  const t = useT();
  return (
    <div role="note">
      <div className="mb-1.5 text-xs text-muted-fg">{t("show.unknown")}</div>
      <pre className="max-h-64 overflow-auto rounded bg-muted/50 p-2 font-mono text-2xs whitespace-pre-wrap">{summary(raw)}</pre>
    </div>
  );
}
