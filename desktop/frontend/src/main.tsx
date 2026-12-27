import ReactDOM from "react-dom/client";
import { Events, System, Window } from "@wailsio/runtime";
import { installErrorReports } from "./errorReport";
import { Root } from "./Root";
import { Projects } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { reportSettingsNotice } from "./settingsNotice";
import { toasts } from "./toasts";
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
// Before anything that can fail.
installErrorReports();

installWindowChrome(document.documentElement, {
  isMac: () => System.IsMac(),
  environmentOS: async () => (await System.Environment()).OS,
  isFullscreen: () => Window.IsFullscreen(),
  onFullscreen: (cb) => {
    const offs = fullscreenEvents.map(([name, on]) => Events.On(name, () => cb(on)));
    return () => offs.forEach((off) => off());
  },
});

// Settings that did not load at this start (settingsNotice.ts).
void reportSettingsNotice(Projects.SettingsNotice, toasts.push);

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(<Root />);
