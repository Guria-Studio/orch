import { describe, expect, it } from "vitest";
import { brandFor, monogram } from "./agentBrand";

describe("brandFor", () => {
  it("names the agents orch knows, by ACP id or by CLI id", () => {
    expect(brandFor("claude-acp").name).toBe("Claude");
    expect(brandFor("claude").name).toBe("Claude");
    expect(brandFor("codex-acp").name).toBe("Codex");
    expect(brandFor("antigravity-acp").name).toBe("Antigravity");
    expect(brandFor("agy").name).toBe("Antigravity");
    expect(brandFor("opencode").name).toBe("OpenCode");
    expect(brandFor("gemini").name).toBe("Gemini");
    expect(brandFor("pi-acp").name).toBe("Pi");
    expect(brandFor("muse-code").name).toBe("Muse");
  });

  it("draws a Simple Icons mark only for the brands it has, a monogram for the rest", () => {
    for (const id of ["claude-acp", "gemini", "opencode", "pi-acp"]) expect(brandFor(id).path, id).toMatch(/^M|^m/);
    for (const id of ["codex-acp", "antigravity-acp", "muse-code"]) {
      expect(brandFor(id).path, id).toBeUndefined();
      expect(brandFor(id).monogram, id).not.toBe("");
    }
  });

  it("gives an unknown id a neutral monogram named after the id", () => {
    const b = brandFor("my-agent");
    expect(b.name).toBe("my-agent");
    expect(b.path).toBeUndefined();
    expect(b.monogram).toBe("MA");
    expect(b.accent).toBeUndefined();
    expect(brandFor("").monogram).toBe("?");
  });

  it("keeps a brand color only where it reads on the dark theme", () => {
    expect(brandFor("claude-acp").accent).toBe("#D97757");
    expect(brandFor("gemini").accent).toBe("#8E75B2");
    // OpenCode's and Pi's marks are black: they stay in the text color.
    expect(brandFor("opencode").accent).toBeUndefined();
    expect(brandFor("pi-acp").accent).toBeUndefined();
  });
});

describe("monogram", () => {
  it("is two initials of a name of two words or more, else its first two letters", () => {
    expect(monogram("my-agent")).toBe("MA");
    expect(monogram("Fast agent tool")).toBe("FA");
    expect(monogram("mine")).toBe("Mi");
    expect(monogram("x")).toBe("X");
    expect(monogram("  ")).toBe("?");
  });
});
