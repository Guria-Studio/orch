import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import { completeCommand, draftExtra, fuzzyScore, imageProblem, insertMention, mentionAt, mentionRanges, pruneMentions, rankCommands, rankPaths, readPathDrag, relInRoot, setPathDrag, slashQuery, splitDataURL, toBlocks, MAX_IMAGES, PATH_DRAG_TYPE } from "./composer";

describe("draftExtra", () => {
  it("is nothing for plain text, so the message goes as before", () => {
    expect(draftExtra("hello @x.go", [], [])).toBeUndefined();
    expect(draftExtra("hello", ["x.go"], [])).toBeUndefined(); // its token is gone
  });
  it("carries blocks, and the images as data URLs for the thread", () => {
    expect(draftExtra("see @x.go", ["x.go"], [])).toEqual({ blocks: [{ kind: "text", text: "see " }, { kind: "resource_link", path: "x.go" }], images: [] });
    expect(draftExtra("", [], [{ mimeType: "image/png", data: "AAAA" }])).toEqual({
      blocks: [{ kind: "image", mimeType: "image/png", data: "AAAA" }],
      images: ["data:image/png;base64,AAAA"],
    });
  });
});

describe("dragging a path from the tree", () => {
  const transfer = () => {
    const data = new Map<string, string>();
    return { types: [] as string[], setData(t: string, v: string) { data.set(t, v); this.types.push(t); }, getData: (t: string) => data.get(t) ?? "" };
  };
  it("round-trips the folder, the path and whether it is a folder, plus @path as text", () => {
    const dt = transfer();
    setPathDrag(dt, { root: "/p", path: "src/a b.go", dir: false });
    expect(dt.types).toContain(PATH_DRAG_TYPE);
    expect(dt.getData("text/plain")).toBe("@src/a b.go");
    expect(readPathDrag(dt)).toEqual({ root: "/p", path: "src/a b.go", dir: false });
  });
  it("ignores anything else", () => {
    const dt = transfer();
    dt.setData(PATH_DRAG_TYPE, "{not json");
    expect(readPathDrag(dt)).toBeNull();
    const other = transfer();
    other.setData(PATH_DRAG_TYPE, JSON.stringify({ root: 1, path: "x" }));
    expect(readPathDrag(other)).toBeNull();
    expect(readPathDrag(transfer())).toBeNull();
  });
});

describe("relInRoot", () => {
  it("is a dropped file's path inside the folder, or null", () => {
    expect(relInRoot("/p", "/p/img/a.png")).toBe("img/a.png");
    expect(relInRoot("/p/", "/p/a.png")).toBe("a.png");
    expect(relInRoot("/p", "/pq/a.png")).toBeNull();
    expect(relInRoot("/p", "/p")).toBeNull();
    expect(relInRoot("/p", "/p/../etc/x.png")).toBeNull();
  });
});

const cmds = [
  { name: "compact", description: "Compact the session" },
  { name: "web", description: "Search the web", input: { hint: "query" } },
  { name: "review", description: "Review changes" },
  { name: "init", description: "guided AGENTS.md setup" },
];

describe("slash commands", () => {
  it("opens only for a / at the very start, before any space", () => {
    expect(slashQuery("/")).toBe("");
    expect(slashQuery("/re")).toBe("re");
    expect(slashQuery("/review now")).toBeNull();
    expect(slashQuery(" /re")).toBeNull();
    expect(slashQuery("a /re")).toBeNull();
    expect(slashQuery("")).toBeNull();
    expect(slashQuery("/re\nx")).toBeNull();
  });

  it("ranks prefix over substring over subsequence, and drops what does not match", () => {
    expect(rankCommands(cmds, "").map((c) => c.name)).toEqual(["compact", "web", "review", "init"]); // the agent's order
    expect(rankCommands(cmds, "re").map((c) => c.name)).toEqual(["review"]);
    expect(rankCommands(cmds, "e").map((c) => c.name)).toEqual(["web", "review"]); // substring, shorter first
    expect(rankCommands(cmds, "cpt").map((c) => c.name)).toEqual(["compact"]); // subsequence
    expect(rankCommands(cmds, "zzz")).toEqual([]);
    expect(rankCommands(cmds, "WEB").map((c) => c.name)).toEqual(["web"]);
  });

  it("scores a fuzzy match, or null", () => {
    expect(fuzzyScore("", "x")).toBe(0);
    expect(fuzzyScore("abc", "abc")!).toBeGreaterThan(fuzzyScore("abc", "abcd")!);
    expect(fuzzyScore("ac", "abc")).not.toBeNull();
    expect(fuzzyScore("ca", "abc")).toBeNull();
  });

  it("completes to the name and a space, ready for the input", () => {
    expect(completeCommand("web")).toBe("/web ");
  });
});

describe("@ mentions", () => {
  it("finds the mention being typed at the caret, never inside an email address", () => {
    expect(mentionAt("@", 1)).toEqual({ start: 0, query: "" });
    expect(mentionAt("look at @src/ma", 15)).toEqual({ start: 8, query: "src/ma" });
    expect(mentionAt("look at @src/ma and", 15)).toEqual({ start: 8, query: "src/ma" });
    expect(mentionAt("mail me@example.com", 19)).toBeNull();
    expect(mentionAt("@a b", 4)).toBeNull(); // a space ends it
    expect(mentionAt("x\n@doc", 6)).toEqual({ start: 2, query: "doc" });
    expect(mentionAt("no at here", 5)).toBeNull();
  });

  it("ranks files and folders: name prefix first, then shorter paths", () => {
    const hits = [
      { path: "web/src/main.tsx", name: "main.tsx", dir: false },
      { path: "src", name: "src", dir: true },
      { path: "docs/MAIN-notes.md", name: "MAIN-notes.md", dir: false },
      { path: "internal/domain.go", name: "domain.go", dir: false },
    ];
    expect(rankPaths(hits, "main").map((h) => h.path)).toEqual(["web/src/main.tsx", "docs/MAIN-notes.md", "internal/domain.go"]);
    expect(rankPaths(hits, "src").map((h) => h.path)).toEqual(["src", "web/src/main.tsx"]);
    expect(rankPaths(hits, "main", 1)).toHaveLength(1);
    expect(rankPaths(hits, "")).toHaveLength(4);
  });

  it("inserts the mention as a token followed by a space, replacing what was typed", () => {
    expect(insertMention("look at @ma", 8, 11, "src/main.go")).toEqual({ text: "look at @src/main.go ", caret: 21 });
    expect(insertMention("@ma and more", 0, 3, "docs/año nuevo.md")).toEqual({ text: "@docs/año nuevo.md and more", caret: 18 });
  });

  it("locates tracked mentions, the longest first, not inside an email or a longer name", () => {
    const text = "see @docs/año nuevo.md, @src and me@src; @src/a.tsx";
    expect(mentionRanges(text, ["src", "docs/año nuevo.md", "src/a.ts"])).toEqual([
      { start: 4, end: 22, path: "docs/año nuevo.md" },
      { start: 24, end: 28, path: "src" },
    ]);
    expect(mentionRanges("@src/a.ts", ["src", "src/a.ts"])).toEqual([{ start: 0, end: 9, path: "src/a.ts" }]);
  });

  it("forgets a mention whose token was deleted", () => {
    expect(pruneMentions("only @a.go here", ["a.go", "b.go"])).toEqual(["a.go"]);
    expect(pruneMentions("", ["a.go"])).toEqual([]);
  });
});

describe("toBlocks", () => {
  it("is one text block when nothing is attached", () => {
    expect(toBlocks("hello", [], [])).toEqual([{ kind: "text", text: "hello" }]);
  });

  it("puts each mention as a resource link where it was written", () => {
    expect(toBlocks("fix @src/a b.go and @docs/ñ.md please", ["src/a b.go", "docs/ñ.md"], [])).toEqual([
      { kind: "text", text: "fix " },
      { kind: "resource_link", path: "src/a b.go" },
      { kind: "text", text: " and " },
      { kind: "resource_link", path: "docs/ñ.md" },
      { kind: "text", text: " please" },
    ]);
  });

  it("leaves an email address as text, and a mention made twice links once", () => {
    expect(toBlocks("ask me@a.go about @a.go and @a.go", ["a.go"], [])).toEqual([
      { kind: "text", text: "ask me@a.go about " },
      { kind: "resource_link", path: "a.go" },
      { kind: "text", text: " and @a.go" },
    ]);
  });

  it("adds the images after the text", () => {
    expect(toBlocks("look", [], [{ mimeType: "image/png", data: "AAAA" }])).toEqual([
      { kind: "text", text: "look" },
      { kind: "image", mimeType: "image/png", data: "AAAA" },
    ]);
    expect(toBlocks("", [], [{ mimeType: "image/png", data: "AAAA" }])).toEqual([{ kind: "image", mimeType: "image/png", data: "AAAA" }]);
  });
});

describe("images", () => {
  afterEach(() => setLanguage("en"));
  it("takes PNG, JPEG, GIF and WebP up to 5 MB, four per message", () => {
    expect(imageProblem({ type: "image/png", size: 1000 }, 0)).toBeUndefined();
    expect(imageProblem({ type: "image/webp", size: 5 * 1024 * 1024 }, 3)).toBeUndefined();
    expect(imageProblem({ type: "image/svg+xml", size: 10 }, 0)).toMatch(/PNG, JPEG, GIF or WebP/);
    expect(imageProblem({ type: "image/png", size: 5 * 1024 * 1024 + 1 }, 0)).toMatch(/5 MB/);
    expect(imageProblem({ type: "image/png", size: 10 }, MAX_IMAGES)).toMatch(/at most 4/);
  });

  it("says why in the app's language", () => {
    setLanguage("es");
    expect(imageProblem({ type: "image/png", size: 6 * 1024 * 1024, name: "shot.png" }, 0)).toBe("shot.png pesa más de 5 MB");
    setLanguage("pt");
    expect(imageProblem({ type: "image/png", size: 6 * 1024 * 1024 }, 0)).toBe("A imagem tem mais de 5 MB");
  });

  it("splits a data URL into its type and base64", () => {
    expect(splitDataURL("data:image/png;base64,AAAA")).toEqual({ mimeType: "image/png", data: "AAAA" });
    expect(splitDataURL("nope")).toBeNull();
  });
});
