import { describe, expect, it } from "vitest";
import type { Share } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import { activeShares, isQuickTunnelURL, openableURL, pollDelay, sharedPort, SHARE_POLL_FAST, SHARE_POLL_SLOW } from "./shares";

const mk = (over: Partial<Share>): Share => ({ id: "a", root: "/p", port: 5173, process: "node", url: "", state: "starting", startedAt: "", error: "", ...over });

describe("isQuickTunnelURL", () => {
  it("takes only a whole quick tunnel address", () => {
    expect(isQuickTunnelURL("https://seasonal-deck-organisms-sf.trycloudflare.com")).toBe(true);
    for (const bad of [
      "",
      "https://api.trycloudflare.com",
      "http://seasonal-deck.trycloudflare.com",
      "https://seasonal-deck.trycloudflare.com/x",
      "https://seasonal-deck.trycloudflare.com.evil.com",
      "https://evil.com/?https://seasonal-deck.trycloudflare.com",
      "javascript:alert(1)",
      " https://seasonal-deck.trycloudflare.com",
    ])
      expect(isQuickTunnelURL(bad), bad).toBe(false);
  });
});

describe("openableURL", () => {
  it("is the URL only of a live share whose URL is a quick tunnel's", () => {
    const url = "https://seasonal-deck-organisms-sf.trycloudflare.com";
    expect(openableURL(mk({ state: "live", url }))).toBe(url);
    expect(openableURL(mk({ state: "starting", url }))).toBe("");
    expect(openableURL(mk({ state: "failed", url }))).toBe("");
    expect(openableURL(mk({ state: "live", url: "https://evil.com" }))).toBe("");
  });
});

describe("activeShares / sharedPort", () => {
  const list = [mk({ id: "1", port: 1, state: "live" }), mk({ id: "2", port: 2, state: "failed" }), mk({ id: "3", port: 3, state: "starting" }), mk({ id: "4", port: 4, state: "stopped" })];
  it("counts starting and live only", () => {
    expect(activeShares(list).map((s) => s.id)).toEqual(["1", "3"]);
  });
  it("finds the active share of a port, not a failed one", () => {
    expect(sharedPort(list, 1)?.id).toBe("1");
    expect(sharedPort(list, 2)).toBeUndefined();
    expect(sharedPort(list, 9)).toBeUndefined();
  });
});

describe("pollDelay", () => {
  it("does not poll when nothing is exposed", () => {
    expect(pollDelay([])).toBeNull();
    expect(pollDelay([mk({ state: "failed" }), mk({ state: "stopped" })])).toBeNull();
  });
  it("is quick while one is starting, slow once all are live", () => {
    expect(pollDelay([mk({ state: "live" }), mk({ state: "starting" })])).toBe(SHARE_POLL_FAST);
    expect(pollDelay([mk({ state: "live" })])).toBe(SHARE_POLL_SLOW);
    expect(SHARE_POLL_FAST).toBeGreaterThanOrEqual(1000);
    expect(SHARE_POLL_SLOW).toBeGreaterThanOrEqual(15000);
  });
});
