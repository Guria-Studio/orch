import { MessageSquare } from "lucide-react";
import type { Conversation } from "../chat";
import { useT } from "../i18n";
import { STATE } from "../stateColors";

// The conversations listed under a project's open checkout row: the old
// folder row's list. `ids` come from the model, newest first.
export function CheckoutChats({
  ids,
  conversations,
  chatId,
  onConversation,
}: {
  ids: string[];
  conversations: Conversation[];
  chatId: string;
  onConversation: (id: string) => void;
}) {
  const t = useT();
  const byId = new Map(conversations.map((c) => [c.id, c]));
  return (
    <>
      {ids.flatMap((id) => {
        const c = byId.get(id);
        if (!c) return [];
        return [
          <button
            key={c.id}
            type="button"
            onClick={() => onConversation(c.id)}
            aria-current={chatId === c.id ? "true" : undefined}
            className={`flex h-7 w-full items-center gap-2 rounded-md pr-2 pl-12 text-left ${chatId === c.id ? "bg-sidebar-accent text-fg" : "text-fg/80 hover:bg-white/5"}`}
          >
            <MessageSquare className="size-3.5 shrink-0 text-accent-soft" strokeWidth={1.75} />
            <span className="truncate text-[13px]">{c.title || t("shell.tab.new_conversation")}</span>
            {c.busy && <span className={`ml-auto size-1.5 shrink-0 animate-pulse rounded-full ${STATE["in-progress"].dot}`} />}
          </button>,
        ];
      })}
    </>
  );
}
