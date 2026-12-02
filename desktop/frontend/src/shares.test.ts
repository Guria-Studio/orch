import { afterEach, describe, expect, it } from "vitest";
import type { Share, ShareFacts } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import { setLanguage } from "./i18n";
import { activeShares, isQuickTunnelURL, openableURL, pollDelay, shareErrorText, sharedPort, shareWarnings, SHARE_POLL_FAST, SHARE_POLL_SLOW } from "./shares";

afterEach(() => setLanguage("en"));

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

describe("shareErrorText", () => {
  it("translates the share's code and keeps cloudflared's own lines after it", () => {
    const s = mk({ state: "failed", error: "cloudflared exited (code 1): boom", errorCode: "share.cloudflared_exited_code", errorParams: { exitCode: "1", detail: "boom" } });
    expect(shareErrorText(s)).toBe("cloudflared exited (code 1): boom");
    setLanguage("es");
    expect(shareErrorText(s)).toBe("cloudflared terminó (código 1): boom");
    setLanguage("pt");
    expect(shareErrorText(s)).toBe("o cloudflared encerrou (código 1): boom");
  });
  it("is the Go text when there is no code", () => {
    setLanguage("es");
    expect(shareErrorText(mk({ error: "could not start cloudflared: x" }))).toBe("could not start cloudflared: x");
    expect(shareErrorText(mk({}))).toBe("");
  });
});

describe("shareWarnings", () => {
  const facts = (over: Partial<ShareFacts>): ShareFacts => ({ root: "/p", port: 5173, process: "node", command: "", warnings: [], warningCodes: [], token: "", expiresAt: "", ...over });
  it("says each warning by its code, with the port, else as the Go side wrote it", () => {
    const f = facts({ warnings: ["A public URL … localhost:5173.", "Unknown one"], warningCodes: ["share.warning.public_url", "share.warning.nope"] });
    setLanguage("pt");
    expect(shareWarnings(f)).toEqual(["Será criada uma URL pública na internet que aponta para localhost:5173.", "Unknown one"]);
    setLanguage("es");
    expect(shareWarnings(facts({ warnings: ["x"], warningCodes: null }))).toEqual(["x"]);
  });
});
