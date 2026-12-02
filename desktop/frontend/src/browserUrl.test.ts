import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import { fileRouteURL, isAllowedURL, parseBrowserInput } from "./browserUrl";

afterEach(() => setLanguage("en"));

const ok = (text: string) => {
  const r = parseBrowserInput(text);
  return r.ok ? r.url : `refused:${r.reason}`;
};

describe("parseBrowserInput", () => {
  it("adds http for a local host or host:port and https for a bare domain", () => {
    expect(ok("localhost:5173")).toBe("http://localhost:5173/");
    expect(ok("localhost")).toBe("http://localhost/");
    expect(ok("127.0.0.1:8080/p?x=1")).toBe("http://127.0.0.1:8080/p?x=1");
    expect(ok("[::1]:3000")).toBe("http://[::1]:3000/");
    expect(ok("192.168.1.5:3000")).toBe("http://192.168.1.5:3000/");
    expect(ok("myhost:3000")).toBe("http://myhost:3000/");
    expect(ok("app.localhost:3000")).toBe("http://app.localhost:3000/");
    expect(ok("example.com")).toBe("https://example.com/");
    expect(ok("  example.com/a/b  ")).toBe("https://example.com/a/b");
  });
  it("keeps an http or https address as typed", () => {
    expect(ok("https://a.dev/x#y")).toBe("https://a.dev/x#y");
    expect(ok("HTTP://Example.com")).toBe("http://example.com/");
  });
  it("accepts about:blank, exactly", () => {
    expect(ok("about:blank")).toBe("about:blank");
    expect(ok("About:Blank")).toBe("about:blank");
    expect(ok("about:blank#x")).toBe("refused:scheme");
  });
  it("refuses every other scheme", () => {
    for (const t of ["file:///etc/passwd", "javascript:alert(1)", "data:text/html,<b>", "wails://localhost/api/x", "ftp://a.com", "mailto:a@b.c", "chrome://settings", "view-source:http://a.com", "JaVaScRiPt:1"]) {
      expect(ok(t)).toBe("refused:scheme");
    }
  });
  it("does not turn search text into an address", () => {
    expect(ok("how to center a div")).toBe("refused:search");
    expect(ok("hello")).toBe("refused:search");
    expect(ok("what is 1.5 times 2?")).toBe("refused:search");
  });
  it("refuses an empty one and credentials", () => {
    expect(ok("")).toBe("refused:empty");
    expect(ok("   ")).toBe("refused:empty");
    expect(ok("https://user:pw@example.com")).toBe("refused:invalid");
    expect(ok("http://")).toBe("refused:invalid");
    expect(ok("//evil.com")).toBe("refused:search");
  });
  it("has a hint for each refusal", () => {
    const r = parseBrowserInput("javascript:1");
    expect(!r.ok && r.hint.length > 0).toBe(true);
  });
  it("gives the hint in the current language", () => {
    setLanguage("es");
    const r = parseBrowserInput("javascript:1");
    expect(!r.ok && r.hint).toBe("Aquí solo se abren direcciones http, https y about:blank.");
    setLanguage("pt");
    const e = parseBrowserInput("");
    expect(!e.ok && e.hint).toBe("Digite um endereço: localhost:5173, example.com");
  });
});

describe("isAllowedURL", () => {
  const origin = "wails://localhost";
  it("allows http, https and about:blank", () => {
    expect(isAllowedURL("http://localhost:5173/", origin)).toBe(true);
    expect(isAllowedURL("https://example.com", origin)).toBe(true);
    expect(isAllowedURL("about:blank", origin)).toBe(true);
  });
  it("refuses the rest, including the app itself except the file route", () => {
    for (const u of ["", "file:///etc/passwd", "javascript:1", "data:text/html,x", "wails://localhost/", "wails://localhost/api/portfolio", "wails://localhost/p/x/api", "wails://other/_file/a/b.html", "http://u:p@a.com/", "/_file/a/b.html", "blob:http://a.com/x"]) {
      expect(isAllowedURL(u, origin)).toBe(false);
    }
    expect(isAllowedURL("wails://localhost/_file/abc123/index.html", origin)).toBe(true);
    expect(isAllowedURL("wails://localhost/_file/abc123/index.html", "")).toBe(false);
  });
});

describe("fileRouteURL", () => {
  it("puts the app's origin before the route's path, and nothing else", () => {
    expect(fileRouteURL("wails://localhost", "/_file/ab/index.html")).toBe("wails://localhost/_file/ab/index.html");
    expect(() => fileRouteURL("wails://localhost", "/api/x")).toThrow();
    expect(() => fileRouteURL("wails://localhost", "//evil.com/_file/x")).toThrow();
  });
});
