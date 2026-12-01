import { describe, expect, it } from "vitest";
import { isImage, isMarkdown, langFor, resolveLink } from "./highlight";

describe("langFor", () => {
  it("knows a file by its extension, through shiki's aliases", () => {
    expect(langFor("src/App.tsx")).toBe("tsx");
    expect(langFor("main.go")).toBe("go");
    expect(langFor("a/b/script.py")).toBe("python");
    expect(langFor("config.yml")).toBe("yaml");
  });

  it("knows the files named without an extension", () => {
    expect(langFor("Dockerfile")).toBe("docker");
    expect(langFor("sub/Makefile")).toBe("make");
    expect(langFor(".env.local")).toBe("dotenv");
  });

  it("leaves unknown files plain", () => {
    expect(langFor("LICENSE")).toBeNull();
    expect(langFor("data.unknownext")).toBeNull();
  });

  it("tells images apart, svg and ico included", () => {
    for (const p of ["a.png", "b.JPG", "c.jpeg", "favicon.ico", "logo.svg", "x.webp", "y.gif"]) expect(isImage(p)).toBe(true);
    expect(isImage("main.go")).toBe(false);
  });

  it("tells markdown apart", () => {
    expect(isMarkdown("docs/README.md")).toBe(true);
    expect(isMarkdown("notes.markdown")).toBe(true);
    expect(isMarkdown("main.go")).toBe(false);
  });
});

describe("resolveLink", () => {
  it("opens the web outside the window", () => {
    expect(resolveLink("README.md", "https://example.com/x")).toEqual({ kind: "external", url: "https://example.com/x" });
  });

  it("resolves a relative path against the file's folder", () => {
    expect(resolveLink("docs/guide/intro.md", "../api.md#auth")).toEqual({ kind: "file", path: "docs/api.md" });
    expect(resolveLink("README.md", "./docs/a.md")).toEqual({ kind: "file", path: "docs/a.md" });
  });

  it("goes nowhere for an anchor, an absolute path, another scheme, or out of the folder", () => {
    for (const href of ["#top", "/etc/passwd", "file:///etc/passwd", "javascript:alert(1)", "../../x.md", undefined]) {
      expect(resolveLink("docs/a.md", href)).toEqual({ kind: "none" });
    }
  });
});
