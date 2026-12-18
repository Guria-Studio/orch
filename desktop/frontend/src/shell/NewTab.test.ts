import { describe, expect, it } from "vitest";
import { webURL } from "./NewTab";

describe("webURL", () => {
  it("is the address for something that is one, and empty for an agent's name or anything refused", () => {
    expect(webURL("localhost:5173")).toBe("http://localhost:5173/");
    expect(webURL("example.com")).toBe("https://example.com/");
    expect(webURL("https://a.dev/x")).toBe("https://a.dev/x");
    expect(webURL("claude-acp")).toBe("");
    expect(webURL("javascript:alert(1)")).toBe("");
    expect(webURL("file:///etc/passwd")).toBe("");
    expect(webURL("about:blank")).toBe("");
    expect(webURL("  ")).toBe("");
  });
});
