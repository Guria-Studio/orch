// The run log's lines, read: `orch run` logs through Go's default slog
// handler, which writes through the log package with LstdFlags —
//
//	2026/12/22 12:47:11 INFO not merging a dependency's branch: ... task=F1.3.T1 dep=F1.1.T3
//
// the host's local time to the second, the level, the message as written,
// then key=value attributes, a value quoted (strconv.Quote) when it holds a
// space, an `=`, a quote or is empty. Anything else (the estimate line, a
// note, a gate's summary) is text. Pure: the run panel's feed (runFeed.ts)
// reads these; the raw log stays what "View log" shows.

export type LogLevel = "DEBUG" | "INFO" | "WARN" | "ERROR";
/** A wall-clock reading in the host's timezone, month 1-12. */
export type Wall = { y: number; mo: number; d: number; h: number; mi: number; s: number };
export type LogLine =
  | { kind: "slog"; wall: Wall; level?: LogLevel; msg: string; attrs: Record<string, string>; keys: string[]; raw: string }
  | { kind: "text"; raw: string };

const STAMP = /^(\d{4})\/(\d{2})\/(\d{2}) (\d{2}):(\d{2}):(\d{2})(?:\.\d+)? (.*)$/;
const LEVELS = new Set<string>(["DEBUG", "INFO", "WARN", "ERROR"]);
// One ` key=value`: a bare key, then a Go-quoted string or a bare value.
const ATTR = / ([^\s="]+)=("(?:[^"\\]|\\.)*"|[^\s"]*)/y;

/** A Go-quoted string's text: strconv.Quote's escapes, \xHH and \u included. */
export function unquoteGo(q: string): string {
  return q.slice(1, -1).replace(/\\(x[0-9a-fA-F]{2}|u[0-9a-fA-F]{4}|U[0-9a-fA-F]{8}|.)/g, (_, e: string) => {
    if (e.length > 1) return String.fromCodePoint(parseInt(e.slice(1), 16));
    return ({ n: "\n", t: "\t", r: "\r", a: "\x07", b: "\b", f: "\f", v: "\v" } as Record<string, string>)[e] ?? e;
  });
}

// The attributes, when all of s (from a space on) is attributes; null when it is not.
function attrsOf(s: string): { attrs: Record<string, string>; keys: string[] } | null {
  const attrs: Record<string, string> = {};
  const keys: string[] = [];
  ATTR.lastIndex = 0;
  while (ATTR.lastIndex < s.length) {
    const at = ATTR.lastIndex;
    const m = ATTR.exec(s);
    if (!m || m.index !== at) return null;
    const v = m[2].startsWith('"') ? unquoteGo(m[2]) : m[2];
    if (!(m[1] in attrs)) keys.push(m[1]);
    attrs[m[1]] = v;
  }
  return keys.length > 0 ? { attrs, keys } : null;
}

/**
 * The message and the attributes after it. The message is free text (it may
 * hold `:` or even `a=b`), so the split is the leftmost space after which
 * everything reads as attributes.
 */
function splitMessage(rest: string): { msg: string; attrs: Record<string, string>; keys: string[] } {
  for (let i = rest.indexOf(" "); i >= 0; i = rest.indexOf(" ", i + 1)) {
    const a = attrsOf(rest.slice(i));
    if (a) return { msg: rest.slice(0, i), ...a };
  }
  return { msg: rest, attrs: {}, keys: [] };
}

export function parseLogLine(line: string): LogLine {
  const m = STAMP.exec(line);
  if (!m) return { kind: "text", raw: line };
  const [y, mo, d, h, mi, s] = m.slice(1, 7).map(Number);
  let rest = m[7];
  let level: LogLevel | undefined;
  const sp = rest.indexOf(" ");
  const head = sp < 0 ? rest : rest.slice(0, sp);
  if (LEVELS.has(head)) {
    level = head as LogLevel;
    rest = sp < 0 ? "" : rest.slice(sp + 1);
  }
  return { kind: "slog", wall: { y, mo, d, h, mi, s }, level, ...splitMessage(rest), raw: line };
}

/** Every non-blank line of the log, in order. */
export function parseLog(text: string): LogLine[] {
  const out: LogLine[] = [];
  for (const raw of text.split("\n")) {
    const line = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
    if (line.trim()) out.push(parseLogLine(line));
  }
  return out;
}

/** The instant a wall-clock reading names on a host offsetMin minutes east of UTC. */
export function logTime(w: Wall, offsetMin: number): number {
  return Date.UTC(w.y, w.mo - 1, w.d, w.h, w.mi, w.s) - offsetMin * 60_000;
}

/** This Mac's offset east of UTC, in minutes. */
export const macOffset = (at: number = Date.now()): number => -new Date(at).getTimezoneOffset();

const SLACK = 2 * 60_000;
const STEP = 15; // every timezone is a multiple of 15 minutes from UTC

/**
 * The timezone a log's clock reads in, minutes east of UTC. The log names no
 * zone, and a server's run logs in the server's. This Mac's offset, when the
 * log's first and last lines then fall inside the run (after it started,
 * not in the future); else the offset nearest this Mac's that does; this
 * Mac's when nothing tells (no start, no timestamped line, nothing fits).
 */
export function hostOffset(walls: readonly Wall[], startedAt: number | undefined, now: number, mac: number): number {
  if (walls.length === 0 || startedAt === undefined || !Number.isFinite(startedAt)) return mac;
  const first = walls[0];
  const last = walls[walls.length - 1];
  const fits = (off: number) => logTime(first, off) >= startedAt - SLACK && logTime(last, off) <= now + SLACK;
  if (fits(mac)) return mac;
  let best: number | undefined;
  for (let off = -12 * 60; off <= 14 * 60; off += STEP) {
    if (fits(off) && (best === undefined || Math.abs(off - mac) < Math.abs(best - mac))) best = off;
  }
  return best ?? mac;
}
