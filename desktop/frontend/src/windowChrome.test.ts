import { describe, expect, it } from "vitest";
import { installWindowChrome, type ChromeRuntime } from "./windowChrome";

// A runtime whose answers the test holds, and whose fullscreen events it fires.
function fake(opts: { mac: boolean; os?: string; fullscreen?: boolean }) {
  let fire: (on: boolean) => void = () => {};
  let off = false;
  const rt: ChromeRuntime = {
    isMac: () => opts.mac,
    environmentOS: async () => opts.os ?? "",
    isFullscreen: async () => opts.fullscreen ?? false,
    onFullscreen: (cb) => {
      fire = cb;
      return () => (off = true);
    },
  };
  return { rt, fire: (on: boolean) => fire(on), unsubscribed: () => off };
}
const tick = () => new Promise((r) => setTimeout(r, 0));

describe("installWindowChrome", () => {
  it("marks a mac window at once, and drops the mark in full screen", async () => {
    const root = { dataset: {} as Record<string, string | undefined> };
    const f = fake({ mac: true });
    installWindowChrome(root, f.rt);
    expect(root.dataset.mac).toBe("");
    await tick();
    expect("fullscreen" in root.dataset).toBe(false);
    f.fire(true);
    expect(root.dataset.fullscreen).toBe("");
    f.fire(false);
    expect("fullscreen" in root.dataset).toBe(false);
  });

  it("asks the environment when the runtime does not know the OS yet", async () => {
    const root = { dataset: {} as Record<string, string | undefined> };
    installWindowChrome(root, fake({ mac: false, os: "darwin" }).rt);
    expect("mac" in root.dataset).toBe(false);
    await tick();
    expect(root.dataset.mac).toBe("");
  });

  it("leaves other systems alone, and listens to nothing there", async () => {
    const root = { dataset: {} as Record<string, string | undefined> };
    const f = fake({ mac: false, os: "linux" });
    installWindowChrome(root, f.rt);
    await tick();
    f.fire(true);
    expect(root.dataset).toEqual({});
  });

  it("starts in full screen when the window already is", async () => {
    const root = { dataset: {} as Record<string, string | undefined> };
    installWindowChrome(root, fake({ mac: true, fullscreen: true }).rt);
    await tick();
    expect(root.dataset.fullscreen).toBe("");
  });

  it("stops listening when uninstalled", async () => {
    const root = { dataset: {} as Record<string, string | undefined> };
    const f = fake({ mac: true });
    const stop = installWindowChrome(root, f.rt);
    await tick();
    stop();
    expect(f.unsubscribed()).toBe(true);
  });

  it("survives a runtime that throws or rejects", async () => {
    const root = { dataset: {} as Record<string, string | undefined> };
    installWindowChrome(root, {
      isMac: () => {
        throw new Error("no runtime");
      },
      environmentOS: () => Promise.reject(new Error("no runtime")),
      isFullscreen: () => Promise.reject(new Error("no runtime")),
      onFullscreen: () => () => {},
    });
    await tick();
    expect(root.dataset).toEqual({});
  });
});
