import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import type { AgentInfo, CLIUsage } from "./models";
import { agentsFound, agentsFoundRemote, agentsLabel } from "./statusBarAgents";
import { KNOWN_CLIS } from "./statusBar";
import { t } from "./i18n";

const cli = (id: string, over: Partial<CLIUsage> = {}) => ({ id, name: id, detected: true, off: false, ...over }) as CLIUsage;
const agent = (id: string, c: string) => ({ id, name: id, cli: c }) as AgentInfo;

describe("agentsFound", () => {
  it("finds the detected CLIs of a local usage snapshot and misses the rest", () => {
    const a = agentsFound([cli("claude"), cli("codex"), cli("gemini", { detected: false })]);
    expect(a.found).toEqual(["claude", "codex"]);
    expect(a.missing).toHaveLength(5);
    expect(a.missing).not.toContain("claude");
  });

  it("counts a detected CLI switched off in Settings as found", () => {
    expect(agentsFound([cli("pi", { off: true })]).found).toEqual(["pi"]);
  });
});

describe("agentsFoundRemote", () => {
  it("finds the CLIs the server lists, ignoring rows with no cli", () => {
    const a = agentsFoundRemote([agent("opencode-acp", "opencode"), agent("mine", "")]);
    expect(a.found).toEqual(["opencode"]);
    expect(a.missing).toHaveLength(6);
  });
});

describe("agentsLabel", () => {
  it("names how many are found and how many are not", () => {
    expect(agentsLabel(agentsFound([cli("claude")]), t)).toBe("Agent CLIs: 1 found, 6 not found");
  });
});

describe("KNOWN_CLIS", () => {
  it("is the id list of knownCLIs in desktop/usage.go", () => {
    const src = readFileSync(new URL("../../usage.go", import.meta.url), "utf8");
    const block = src.match(/var knownCLIs = \[\]cliSpec\{([\s\S]*?)\n\}/)?.[1] ?? "";
    const ids = [...block.matchAll(/^\s*\{"([^"]+)"/gm)].map((m) => m[1]);
    expect(ids.length).toBeGreaterThan(0);
    expect([...KNOWN_CLIS]).toEqual(ids);
  });
});
