import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "../i18n";
import { countBySource, filterSkills, formatSize, installMessage, stateLabel, type SkillLike } from "./skillsFilter";

afterEach(() => setLanguage("en"));

const rows: SkillLike[] = [
  { name: "orch-plan", source: "orch", description: "Plan a feature end to end" },
  { name: "astro", source: "claude", description: "Build Astro sites" },
  { name: "astro", source: "agents", description: "Build Astro sites" },
  { name: "Go-Testing", source: "codex", description: "Table tests for Go" },
];

describe("filterSkills", () => {
  it("keeps everything for 'all' and an empty query", () => {
    expect(filterSkills(rows, "all", "  ")).toHaveLength(4);
  });
  it("filters by source", () => {
    expect(filterSkills(rows, "claude", "").map((r) => r.name)).toEqual(["astro"]);
  });
  it("searches name and description, ignoring case and accents", () => {
    expect(filterSkills(rows, "all", "GO-test").map((r) => r.name)).toEqual(["Go-Testing"]);
    expect(filterSkills(rows, "all", "end to END").map((r) => r.name)).toEqual(["orch-plan"]);
  });
  it("combines source and query", () => {
    expect(filterSkills(rows, "agents", "astro")).toHaveLength(1);
    expect(filterSkills(rows, "orch", "astro")).toHaveLength(0);
  });
  it("matches every word of the query, in any order", () => {
    expect(filterSkills(rows, "all", "sites astro")).toHaveLength(2);
  });
});

describe("countBySource", () => {
  it("counts per source, with the total under 'all'", () => {
    expect(countBySource(rows)).toEqual({ all: 4, orch: 1, claude: 1, codex: 1, agents: 1 });
  });
});

describe("formatSize", () => {
  it("is short and human", () => {
    expect(formatSize(0)).toBe("0 B");
    expect(formatSize(900)).toBe("900 B");
    expect(formatSize(2048)).toBe("2.0 KB");
    expect(formatSize(5 * 1024 * 1024)).toBe("5.0 MB");
  });
  it("writes the decimal the language's way", () => {
    setLanguage("es");
    expect(formatSize(2048)).toBe("2,0 KB");
    setLanguage("pt");
    expect(formatSize(1536 * 1024)).toBe("1,5 MB");
    setLanguage("en");
  });
});

describe("what an install did, and a target's state", () => {
  const r = { state: "installed", target: "claude", path: "/h/.claude/skills/x", name: "x" };
  it("is said in each language, and an unknown state as sent", () => {
    expect(installMessage(r)).toBe("Installed in claude: /h/.claude/skills/x");
    expect(stateLabel("different")).toBe("different");
    setLanguage("es");
    expect(installMessage({ ...r, state: "exists" })).toBe('Ya existe una skill "x" distinta en claude; no se tocó.');
    expect(stateLabel("missing")).toBe("no instalada");
    setLanguage("pt");
    expect(installMessage({ ...r, state: "reserved" })).toBe('"x" é uma skill do orch; nada foi alterado.');
    expect(stateLabel("current")).toBe("atualizada");
    expect(installMessage({ ...r, state: "weird" })).toBe("weird");
    expect(stateLabel("weird")).toBe("weird");
    setLanguage("en");
  });
});
