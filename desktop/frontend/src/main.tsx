import React from "react";
import ReactDOM from "react-dom/client";
import { Events, System, Window } from "@wailsio/runtime";
import App from "./App";
import { AgentTrustPrompt } from "./shell/AgentTrustPrompt";
import { FindingsDialog } from "./shell/FindingsDialog";
import { installWindowChrome } from "./windowChrome";
import "./index.css";

// The traffic lights' room in the title strip, on macOS only, and none in
// full screen (windowChrome.ts).
const fullscreenEvents: [string, boolean][] = [
  [Events.Types.Mac.WindowWillEnterFullScreen, true],
  [Events.Types.Mac.WindowDidEnterFullScreen, true],
  [Events.Types.Mac.WindowWillExitFullScreen, false],
  [Events.Types.Mac.WindowDidExitFullScreen, false],
];
installWindowChrome(document.documentElement, {
  isMac: () => System.IsMac(),
  environmentOS: async () => (await System.Environment()).OS,
  isFullscreen: () => Window.IsFullscreen(),
  onFullscreen: (cb) => {
    const offs = fullscreenEvents.map(([name, on]) => Events.On(name, () => cb(on)));
    return () => offs.forEach((off) => off());
  },
});

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <App />
    {/* The question before a folder's own agent command first runs (agentTrust.ts). */}
    <AgentTrustPrompt />
    {/* An agent's report about orch, before it is filed (findings.ts). */}
    <FindingsDialog />
  </React.StrictMode>,
);
