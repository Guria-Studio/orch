import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import {
  alvoDeLinkMarkdown,
  parseWikilink,
  remarkCallouts,
  remarkWikilinks,
  removeLeadingH1,
  resolveTarget,
  WIKI_PREFIX,
} from "./vaultMarkdown";

// Synthetic notes only. The mdast trees are written by hand: remark-parse is
// not a direct dependency of the app.
type N = Record<string, any>; // eslint-disable-line @typescript-eslint/no-explicit-any
const text = (value: string): N => ({ type: "text", value });
const para = (...children: N[]): N => ({ type: "paragraph", children });
const root = (...children: N[]): N => ({ type: "root", children });

describe("parseWikilink", () => {
  it("reads target, heading and alias", () => {
    expect(parseWikilink("Note")).toEqual({ alvo: "Note", heading: null, texto: "Note" });
    expect(parseWikilink("Note|shown")).toEqual({ alvo: "Note", heading: null, texto: "shown" });
    expect(parseWikilink("Dir/Note.md#Part|shown")).toEqual({ alvo: "Dir/Note", heading: "Part", texto: "shown" });
    expect(parseWikilink("Note\\|shown").texto).toBe("shown"); // an escaped pipe inside a table
    expect(parseWikilink("#Part").texto).toBe("Part");
  });
});

describe("alvoDeLinkMarkdown", () => {
  it("takes the target of a relative .md link, and nothing for other links", () => {
    expect(alvoDeLinkMarkdown("../ADRs/ADR-001.md#x")).toBe("../ADRs/ADR-001");
    expect(alvoDeLinkMarkdown("a%20b.md")).toBe("a b");
    expect(alvoDeLinkMarkdown("https://example.com/x.md")).toBeNull();
    expect(alvoDeLinkMarkdown("mailto:a@b.c")).toBeNull();
    expect(alvoDeLinkMarkdown("img.png")).toBeNull();
    expect(alvoDeLinkMarkdown("#anchor")).toBeNull();
  });
});

describe("resolveTarget", () => {
  const links = ["Proj/Modules/Auth OTP", "Proj/ADRs/ADR 001", "Other/Auth OTP"];
  it("matches by path suffix first, then by title, ignoring case and accents", () => {
    expect(resolveTarget("ADRs/ADR 001", links)).toBe("Proj/ADRs/ADR 001");
    expect(resolveTarget("../ADRs/adr 001", links)).toBe("Proj/ADRs/ADR 001");
    expect(resolveTarget("auth otp", links)).toBe("Proj/Modules/Auth OTP"); // first in the note's own order
    expect(resolveTarget("Módules/x", ["a/Modules/x"])).toBe("a/Modules/x");
  });
  it("is null for what the note does not link to", () => {
    expect(resolveTarget("Missing", links)).toBeNull();
    expect(resolveTarget("", links)).toBeNull();
    expect(resolveTarget("..", links)).toBeNull();
  });
});

describe("remarkWikilinks", () => {
  it("turns [[x|y]] in text into a link with the wikilink scheme", () => {
    const tree = root(para(text("see [[Target|the target]] now")));
    remarkWikilinks()(tree);
    const kids = tree.children[0].children;
    expect(kids.map((k: N) => k.type)).toEqual(["text", "link", "text"]);
    expect(kids[1].url).toBe(WIKI_PREFIX + encodeURIComponent("Target"));
    expect(kids[1].children[0].value).toBe("the target");
    expect(kids[0].value).toBe("see ");
    expect(kids[2].value).toBe(" now");
  });
  it("leaves code and existing links alone", () => {
    const tree = root(para({ type: "inlineCode", value: "[[x]]" }, { type: "link", url: "u", children: [text("[[y]]")] }), { type: "code", value: "[[z]]" });
    const before = JSON.stringify(tree);
    remarkWikilinks()(tree);
    expect(JSON.stringify(tree)).toBe(before);
  });
  it("rejoins an alias broken by inline code", () => {
    const tree = root(para(text("[[Note|"), { type: "inlineCode", value: "code" }, text("]] tail")));
    remarkWikilinks()(tree);
    const link = tree.children[0].children.find((k: N) => k.type === "link");
    expect(link.url).toBe(WIKI_PREFIX + encodeURIComponent("Note"));
  });
  it("does nothing to text without wikilinks", () => {
    const tree = root(para(text("plain [one] text")));
    remarkWikilinks()(tree);
    expect(tree.children[0].children).toHaveLength(1);
  });
});

describe("remarkCallouts", () => {
  afterEach(() => setLanguage("en"));
  it("names a callout without a title in the current language", () => {
    setLanguage("es");
    const bq = { type: "blockquote", children: [para(text("[!warning]"))] };
    remarkCallouts()(root(bq));
    expect((bq as N).data.hProperties["data-callout-title"]).toBe("Advertencia");
    setLanguage("pt");
    const tip = { type: "blockquote", children: [para(text("[!hint]"))] };
    remarkCallouts()(root(tip));
    expect((tip as N).data.hProperties["data-callout-title"]).toBe("Dica");
  });
  it("marks a blockquote that opens with [!tip] and drops the marker", () => {
    const bq = { type: "blockquote", children: [para(text("[!tip] Handy\nbody"))] };
    remarkCallouts()(root(bq));
    expect(bq.children[0].children[0].value).toBe("body");
    expect((bq as N).data.hProperties).toEqual({ "data-callout": "tip", "data-callout-title": "Handy" });
  });
  it("falls back to the kind's own title, and ignores plain quotes", () => {
    const bq = { type: "blockquote", children: [para(text("[!WARNING]"))] };
    remarkCallouts()(root(bq));
    expect((bq as N).data.hProperties["data-callout-title"]).toBe("Warning");
    expect(bq.children).toHaveLength(0); // nothing left of the marker paragraph
    const plain = { type: "blockquote", children: [para(text("just a quote"))] };
    remarkCallouts()(root(plain));
    expect((plain as N).data).toBeUndefined();
  });
});

describe("removeLeadingH1", () => {
  it("drops a first heading that repeats the title, ignoring case, accents and punctuation", () => {
    expect(removeLeadingH1("# Auth: OTP\n\nbody", "auth otp")).toBe("body");
    expect(removeLeadingH1("# Other\n\nbody", "Title")).toBe("# Other\n\nbody");
    expect(removeLeadingH1("no heading", "Title")).toBe("no heading");
  });
});
