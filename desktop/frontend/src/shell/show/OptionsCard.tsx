import { useMemo, useState } from "react";
import { Check } from "lucide-react";
import { ChatService } from "../../../bindings/github.com/Guria-Studio/orch/desktop";
import { useT, type MessageKey } from "../../i18n";
import { readOptions } from "../../show";
import { toastError } from "../../toasts";
import type { BodyProps } from "./bodies";
import { useShowActions } from "./actions";

const OUTCOMES: Record<string, MessageKey> = {
  dismissed: "show.options.dismissed",
  cancelled: "show.options.cancelled",
  timed_out: "show.options.timed_out",
};

// The Options component (PRD FR-12, FR-13): the agent's question and one
// button per choice, plus None of these. A click answers through
// ChatService.Answer, as the permission card does (D4); the agent's tool
// call returns with it. Once it ended the buttons are off, the chosen one is
// marked in words, and the outcome is announced. Agent text is text.
export function OptionsCard({ shown, done }: BodyProps) {
  const t = useT();
  const { conversationId } = useShowActions();
  const data = useMemo(() => readOptions(shown.data), [shown.data]);
  const [sending, setSending] = useState(false);
  const ended = !!done;
  const answer = (choice: string) => {
    setSending(true);
    ChatService.Answer(conversationId, shown.id, choice).catch((err) => {
      setSending(false);
      toastError(err);
    });
  };
  const chosen = done?.outcome === "chosen" ? data.choices.find((c) => c.id === done.choice) : undefined;
  const said = !done
    ? t("show.options.waiting")
    : chosen
      ? t("show.options.chosen_label", { label: chosen.label })
      : t(OUTCOMES[done.outcome] ?? "show.options.cancelled");
  const off = ended || sending;
  return (
    <div className={ended ? "opacity-80" : ""}>
      <p className="mb-2 break-words whitespace-pre-wrap">{data.question}</p>
      <div className="flex flex-wrap gap-2">
        {data.choices.map((c) => {
          const mine = chosen?.id === c.id;
          return (
            <button
              key={c.id}
              type="button"
              disabled={off}
              aria-pressed={ended ? mine : undefined}
              onClick={() => answer(c.id)}
              className={`inline-flex items-center gap-1.5 rounded-md border px-3 py-1 text-xs font-medium disabled:cursor-default ${
                mine ? "border-accent bg-accent/10 text-fg" : "border-line-strong hover:bg-muted disabled:hover:bg-transparent"
              }`}
            >
              {mine && <Check aria-hidden className="size-3.5" />}
              <span>{c.label}</span>
              {mine && <span className="text-2xs text-muted-fg">· {t("show.options.chosen")}</span>}
            </button>
          );
        })}
        <button
          type="button"
          disabled={off}
          onClick={() => answer("dismiss")}
          className="rounded-md border border-transparent px-3 py-1 text-xs text-muted-fg hover:bg-muted hover:text-fg disabled:cursor-default disabled:hover:bg-transparent"
        >
          {t("show.options.none")}
        </button>
      </div>
      <div role="status" aria-live="polite" className="mt-2 text-2xs text-muted-fg">
        {said}
      </div>
    </div>
  );
}
