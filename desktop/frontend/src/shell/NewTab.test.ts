import { describe, expect, it } from "vitest";
import { toURL } from "./NewTab";

describe("toURL", () => {
  it("keeps a scheme, adds http for localhost and https otherwise", () => {
    expect(toURL("https://a.dev/x")).toBe("https://a.dev/x");
    expect(toURL("localhost:5173")).toBe("http://localhost:5173");
    expect(toURL("127.0.0.1:8080/p")).toBe("http://127.0.0.1:8080/p");
    expect(toURL("example.com")).toBe("https://example.com");
    expect(toURL("  ")).toBe("");
  });
});
