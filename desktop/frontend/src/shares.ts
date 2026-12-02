import type { Share, ShareFacts } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import { codedText } from "./coded";

// Shared ports: the browser tab's Share button puts a local server on the
// internet through a Cloudflare quick tunnel (desktop/tunnels.go). These are the
// parts of that the page decides without the backend.

// The same address the backend accepts (internal/tunnel's urlPattern), in full.
const QUICK_TUNNEL = /^https:\/\/[a-z0-9]+(?:-[a-z0-9]+)+\.trycloudflare\.com$/;

export const isQuickTunnelURL = (url: string) => QUICK_TUNNEL.test(url);

export const isActive = (s: Share) => s.state === "starting" || s.state === "live";

export const activeShares = (shares: Share[]) => shares.filter(isActive);

// The active share of a port, if any (a failed one does not hold the port).
export const sharedPort = (shares: Share[], port: number) => shares.find((s) => s.port === port && isActive(s));

// The URL a button may copy or open: only a live share's, and only when it is
// a quick tunnel's own address, checked here as well as in Go.
export const openableURL = (s: Share) => (s.state === "live" && isQuickTunnelURL(s.url) ? s.url : "");

export const SHARE_POLL_FAST = 1500; // while a tunnel is coming up
export const SHARE_POLL_SLOW = 30000; // while one is open: notices a server that stopped or a tunnel that died

// How long to wait before asking again, or null when nothing is exposed (then
// only the backend's "shares-changed" event wakes the page).
export function pollDelay(shares: Share[]): number | null {
  const active = activeShares(shares);
  if (!active.length) return null;
  return active.some((s) => s.state === "starting") ? SHARE_POLL_FAST : SHARE_POLL_SLOW;
}

// Why a share failed or is waiting, in the current language. cloudflared's own
// last lines (the "detail" param, already at the end of the Go text) follow
// the translated reason as they are.
export function shareErrorText(s: Share): string {
  if (!s.error) return "";
  const detail = s.errorParams?.detail;
  const text = codedText(s.errorCode, s.errorParams, "");
  if (!text) return s.error;
  return detail ? `${text}: ${detail}` : text;
}

// The confirmation's warnings, each said by its code (the port is the facts'),
// else as the Go side wrote it.
export function shareWarnings(f: ShareFacts): string[] {
  const codes = f.warningCodes ?? [];
  return (f.warnings ?? []).map((w, i) => codedText(codes[i], { port: String(f.port) }, w));
}
