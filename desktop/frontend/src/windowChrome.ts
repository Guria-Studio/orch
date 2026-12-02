// The window's own title bar on macOS (main.go: a hidden, transparent title bar
// over the page, with a unified-compact toolbar): the traffic lights sit over
// the page's top-left corner. The page reserves their room with the CSS
// variable --traffic-lights-w (index.css), on only while <html> carries
// data-mac and not data-fullscreen: other systems draw their own frame, and in
// full screen macOS hides the lights.

export type ChromeRuntime = {
  // Wails' synchronous guess (its environment may not have arrived yet).
  isMac: () => boolean;
  // The OS Wails reports ("darwin", "windows", "linux").
  environmentOS: () => Promise<string>;
  isFullscreen: () => Promise<boolean>;
  // Calls back with true on entering full screen, false on leaving it; returns
  // the unsubscribe.
  onFullscreen: (cb: (on: boolean) => void) => () => void;
};

type Root = { dataset: Record<string, string | undefined> };

const flag = (root: Root, name: string, on: boolean) => {
  if (on) root.dataset[name] = "";
  else delete root.dataset[name];
};

// Marks root (document.documentElement) data-mac and keeps data-fullscreen in
// step with the window; returns what stops listening. A runtime that is not
// there (tests, a plain browser) leaves the page as on any other system.
export function installWindowChrome(root: Root, rt: ChromeRuntime): () => void {
  let stop: (() => void) | null = null;
  let stopped = false;
  const mac = () => {
    if (stop || stopped) return;
    flag(root, "mac", true);
    stop = rt.onFullscreen((on) => flag(root, "fullscreen", on));
    rt.isFullscreen().then(
      (on) => !stopped && flag(root, "fullscreen", on),
      () => {},
    );
  };
  let known = false;
  try {
    known = rt.isMac();
  } catch {
    // no runtime: the environment below decides, or nothing does
  }
  if (known) mac();
  else
    rt.environmentOS().then(
      (os) => os === "darwin" && mac(),
      () => {},
    );
  return () => {
    stopped = true;
    stop?.();
  };
}
