import React, { lazy, Suspense, useEffect, useSyncExternalStore } from "react";
import { Events } from "@wailsio/runtime";
import App from "./App";
import { draftStore } from "./draftStore";
import { quitStore } from "./quit";
import { AgentTrustPrompt } from "./shell/AgentTrustPrompt";
import { WindowCrash } from "./shell/Crash";
import { ErrorBoundary } from "./shell/ErrorBoundary";
import { FindingsDialog } from "./shell/FindingsDialog";
import { RestartConfirm } from "./shell/RestartConfirm";

const QuitDialog = lazy(() => import("./shell/QuitDialog").then((m) => ({ default: m.QuitDialog })));

// The question before quitting (quit.ts). A dialog that cannot load or draw
// shows nothing and acks nothing: the Go side then quits by itself.
function QuitQuestion() {
  const q = useSyncExternalStore(quitStore.subscribe, quitStore.snapshot);
  useEffect(() => Events.On("quit-asked", (e) => quitStore.onQuitAsked(e.data)), []);
  if (!q) return null;
  return (
    <ErrorBoundary resetKey={String(q.round)} fallback={() => null}>
      <Suspense fallback={null}>
        <QuitDialog />
      </Suspense>
    </ErrorBoundary>
  );
}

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
        {/* The question before restarting into a downloaded update (updates.ts). */}
        <RestartConfirm />
      </ErrorBoundary>
      {/* Outside that boundary: it is asked too when the window crashed. */}
      <QuitQuestion />
    </React.StrictMode>
  );
}
