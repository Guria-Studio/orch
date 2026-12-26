import React from "react";
import App from "./App";
import { draftStore } from "./draftStore";
import { AgentTrustPrompt } from "./shell/AgentTrustPrompt";
import { WindowCrash } from "./shell/Crash";
import { ErrorBoundary } from "./shell/ErrorBoundary";
import { FindingsDialog } from "./shell/FindingsDialog";

// How long Reload the window waits for the drafts file.
const FLUSH_LIMIT_MS = 2000;

// The text still waiting for the drafts file goes first; a Go side that does
// not answer does not hold the button. Then the tree mounts again in this same
// page: no location.reload(), which would lose a draft that is in no file.
function reload(reset: () => void) {
  void Promise.race([draftStore.flush(), new Promise((done) => setTimeout(done, FLUSH_LIMIT_MS))]).then(reset);
}

export function Root() {
  return (
    <React.StrictMode>
      <ErrorBoundary fallback={(error, reset) => <WindowCrash error={error} onReload={() => reload(reset)} />}>
        <App />
        {/* The question before a folder's own agent command first runs (agentTrust.ts). */}
        <AgentTrustPrompt />
        {/* An agent's report about orch, before it is filed (findings.ts). */}
        <FindingsDialog />
      </ErrorBoundary>
    </React.StrictMode>
  );
}
