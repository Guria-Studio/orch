import { createContext, useContext } from "react";

// What a component in the chat can do beyond drawing itself (arch 004 C7):
// open a task, ask for a run (F10), put a draft in the composer (F10). The
// thread provides it from its props; a component outside a thread gets the
// defaults, which do nothing.
export type ShowActions = {
  conversationId: string; // ChatService.Answer's first argument
  project: string; // projectBase of the conversation's project ("" when it is not one orch knows)
  root: string; // the conversation's folder, whose tasks tab an Estimate's Run opens
  blocked: string; // why actions cannot go now (the server is offline), "" when they can
  openTask: (project: string, task: string) => void;
  runRequest: (root: string) => void;
  draft: (text: string) => void;
};

const none = () => {};

export const ShowActionsContext = createContext<ShowActions>({ conversationId: "", project: "", root: "", blocked: "", openTask: none, runRequest: none, draft: none });

export const useShowActions = () => useContext(ShowActionsContext);
