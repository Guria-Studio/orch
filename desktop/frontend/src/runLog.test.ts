import { describe, expect, it } from "vitest";
import { hostOffset, logTime, parseLog, parseLogLine, unquoteGo } from "./runLog";

// What `orch run` writes: Go's default slog handler, through the log
// package's LstdFlags — "2006/01/02 15:04:05 LEVEL msg key=value ...", the
// host's local time, values quoted the way strconv.Quote does when needed.

const dep = "2026/12/22 12:47:11 INFO not merging a dependency's branch: its PR is merged, so its work is in the base task=F1.3.T1 dep=F1.1.T3 pr=https://github.com/o/r/pull/4";
const denied = '2026/12/22 12:49:48 WARN the CLI denied tool calls; `orch doctor` says how to allow them if the task needs them task=F1.3.T1 denied="Bash(cd /srv/app && cat a.go; grep -n x \\"b c\\"; ls)"';

describe("parseLogLine", () => {
  it("splits time, level, message and attributes", () => {
    expect(parseLogLine(dep)).toEqual({
      kind: "slog",
      wall: { y: 2026, mo: 12, d: 22, h: 12, mi: 47, s: 11 },
      level: "INFO",
      msg: "not merging a dependency's branch: its PR is merged, so its work is in the base",
      attrs: { task: "F1.3.T1", dep: "F1.1.T3", pr: "https://github.com/o/r/pull/4" },
      keys: ["task", "dep", "pr"],
      raw: dep,
    });
  });

  it("unquotes a quoted value, escapes included", () => {
    const l = parseLogLine(denied);
    expect(l.kind).toBe("slog");
    if (l.kind !== "slog") return;
    expect(l.level).toBe("WARN");
    expect(l.msg).toBe("the CLI denied tool calls; `orch doctor` says how to allow them if the task needs them");
    expect(l.attrs.denied).toBe('Bash(cd /srv/app && cat a.go; grep -n x "b c"; ls)');
  });

  it("keeps a message with a colon and an equals sign whole", () => {
    const l = parseLogLine("2026/12/22 09:00:00 WARN the agent may be stuck: no output for 5m (a=b); `orch task stop --id ID` ends the attempt task=T-1");
    expect(l).toMatchObject({ kind: "slog", msg: "the agent may be stuck: no output for 5m (a=b); `orch task stop --id ID` ends the attempt", attrs: { task: "T-1" } });
  });

  it("reads a message with no attributes", () => {
    expect(parseLogLine("2026/12/22 09:00:00 INFO waiting on CI")).toMatchObject({ kind: "slog", msg: "waiting on CI", attrs: {}, keys: [] });
  });

  it("reads a timestamped line with no level (log.Printf)", () => {
    expect(parseLogLine("2026/12/22 09:00:00 something happened")).toMatchObject({ kind: "slog", level: undefined, msg: "something happened" });
  });

  it("leaves any other line as text", () => {
    expect(parseLogLine("estimate: ≈ 4 tasks · ≈ $4.45")).toEqual({ kind: "text", raw: "estimate: ≈ 4 tasks · ≈ $4.45" });
    expect(parseLogLine("  model: claude/haiku")).toEqual({ kind: "text", raw: "  model: claude/haiku" });
  });
});

describe("parseLog", () => {
  it("drops blank lines and a trailing newline", () => {
    expect(parseLog(`${dep}\n\n${denied}\n`).map((l) => l.kind)).toEqual(["slog", "slog"]);
  });

  it("strips a carriage return", () => {
    expect(parseLog("2026/12/22 09:00:00 INFO waiting on CI\r\n")[0]).toMatchObject({ msg: "waiting on CI" });
  });
});

describe("unquoteGo", () => {
  it("reads Go's escapes", () => {
    expect(unquoteGo('"a\\tb\\n\\"c\\" \\\\ \\x41 \\u00e9"')).toBe('a\tb\n"c" \\ A é');
  });
});

describe("hostOffset: the timezone the log's clock reads in", () => {
  const wall = (h: number, mi: number) => ({ y: 2026, mo: 12, d: 22, h, mi, s: 0 });
  const utc = (h: number, mi: number) => Date.UTC(2026, 11, 22, h, mi);

  it("is this Mac's when the log fits the run in it", () => {
    // Mac at UTC-3; run started 15:40Z (12:40 here); the log says 12:47.
    expect(hostOffset([wall(12, 47), wall(12, 49)], utc(15, 40), utc(15, 55), -180)).toBe(-180);
  });

  it("is the server's when this Mac's would put the log in the future", () => {
    // Server on UTC, Mac at UTC-3: the log says 15:47 for 15:47Z.
    expect(hostOffset([wall(15, 47), wall(15, 49)], utc(15, 40), utc(15, 55), -180)).toBe(0);
  });

  it("is the server's when this Mac's would put the log before the run started", () => {
    // Server on UTC, Mac at UTC+1.
    expect(hostOffset([wall(15, 47)], utc(15, 40), utc(15, 55), 60)).toBe(0);
  });

  it("falls back to this Mac's without a run start or a timestamped line", () => {
    expect(hostOffset([wall(15, 47)], undefined, utc(15, 55), -180)).toBe(-180);
    expect(hostOffset([], utc(15, 40), utc(15, 55), -180)).toBe(-180);
  });

  it("logTime turns the wall clock into an instant", () => {
    expect(logTime(wall(12, 47), -180)).toBe(utc(15, 47));
  });
});
