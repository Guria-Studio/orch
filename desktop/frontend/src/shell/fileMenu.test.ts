import { afterEach, describe, expect, it } from "vitest";
import { setLanguage, type Lang } from "../i18n";
import { absPath, baseOf, buildMenu, dirOf, importSummary, isBrowsable, menuScope, nameProblem, type Caps, type MenuItem } from "./fileMenu";

afterEach(() => setLanguage("en"));

const mac: Caps = { reveal: true, trash: true, apps: [{ id: "default", label: "Default app" }, { id: "terminal", label: "Terminal" }] };
const labels = (items: MenuItem[]) => items.map((i) => (i.kind === "sep" ? "---" : i.id));

describe("buildMenu", () => {
  it("offers the whole menu for a file, in order, with separators", () => {
    expect(labels(buildMenu({ path: "a/b.txt", dir: false }, mac, false))).toEqual([
      "new-file", "new-dir", "---",
      "copy", "copy-path", "copy-rel", "duplicate", "view", "---",
      "open-in", "reveal", "---",
      "rename", "trash",
    ]);
  });
  it("has no View file for a folder, and Paste only when something was copied", () => {
    const ids = labels(buildMenu({ path: "a", dir: true }, mac, true));
    expect(ids).not.toContain("view");
    expect(ids).toContain("paste");
    expect(labels(buildMenu({ path: "a", dir: true }, mac, false))).not.toContain("paste");
  });
  it("lists the apps in the Open in submenu", () => {
    const open = buildMenu({ path: "a", dir: false }, mac, false).find((i) => i.kind === "item" && i.id === "open-in");
    expect(open && open.kind === "item" && labels(open.submenu ?? [])).toEqual(["open:default", "open:terminal"]);
  });
  it("names the system's default app in the language in use, other apps by their own name", () => {
    setLanguage("es");
    const open = buildMenu({ path: "a", dir: false }, mac, false).find((i) => i.kind === "item" && i.id === "open-in");
    expect(open && open.kind === "item" && (open.submenu ?? []).map((i) => (i.kind === "item" ? i.label : ""))).toEqual(["App predeterminada", "Terminal"]);
  });
  it("offers Open in browser only for pages and images, right after View file", () => {
    for (const p of ["index.html", "a/b.HTM", "logo.svg", "x/y.png", "p.JPG", "a.jpeg", "a.gif", "a.webp"]) {
      const ids = labels(buildMenu({ path: p, dir: false }, mac, false));
      expect(ids, p).toContain("browser");
      expect(ids.indexOf("browser")).toBe(ids.indexOf("view") + 1);
    }
    for (const p of ["a.txt", "main.go", "README.md", "a.html.bak", "html", "x.pdf", "a.js"]) {
      expect(labels(buildMenu({ path: p, dir: false }, mac, false)), p).not.toContain("browser");
    }
    expect(labels(buildMenu({ path: "docs.html", dir: true }, mac, false))).not.toContain("browser"); // a folder
    expect(labels(buildMenu(null, mac, false))).not.toContain("browser");
  });
  it("is New file, New folder and Reveal for the background", () => {
    expect(labels(buildMenu(null, mac, false))).toEqual(["new-file", "new-dir", "---", "reveal"]);
  });
  it("drops what the OS cannot do, and the separators around it", () => {
    const none: Caps = { reveal: false, trash: false, apps: [] };
    expect(labels(buildMenu({ path: "a.txt", dir: false }, none, false))).toEqual([
      "new-file", "new-dir", "---", "copy", "copy-path", "copy-rel", "duplicate", "view", "---", "rename",
    ]);
    expect(labels(buildMenu(null, none, false))).toEqual(["new-file", "new-dir"]);
  });
});

describe("buildMenu on a remote root", () => {
  const remote = { server: "dev-box" };
  const find = (items: MenuItem[], id: string) => items.find((i) => i.kind === "item" && i.id === id);
  it("shows Reveal and Open With disabled, with the local-only reason", () => {
    const menu = buildMenu({ path: "a/b.txt", dir: false }, mac, false, remote);
    for (const id of ["reveal", "open-in"]) {
      const it = find(menu, id);
      expect(it && it.kind === "item" && it.disabled, id).toBe(true);
      expect(it && it.kind === "item" && it.submenu, id).toBeUndefined();
    }
    const reveal = find(menu, "reveal");
    expect(reveal && reveal.kind === "item" && reveal.hint).toBe("Reveal in Finder is only for files on this Mac; this one is on dev-box.");
    const open = find(menu, "open-in");
    expect(open && open.kind === "item" && open.hint).toBe("Open With is only for files on this Mac; this one is on dev-box.");
  });
  // The browser tab serves files of this Mac's folders only (Browser.FileURL).
  it("shows Open in browser disabled for a page on a server, saying why", () => {
    const browser = find(buildMenu({ path: "index.html", dir: false }, mac, false, remote), "browser");
    expect(browser && browser.kind === "item" && browser.disabled).toBe(true);
    expect(browser && browser.kind === "item" && browser.hint).toBe("The browser tab previews files on this Mac only; this one is on dev-box.");
  });
  it("does the same for a folder and the background", () => {
    const dir = find(buildMenu({ path: "a", dir: true }, mac, false, remote), "reveal");
    expect(dir && dir.kind === "item" && dir.disabled).toBe(true);
    const bg = buildMenu(null, mac, false, remote);
    expect(find(bg, "open-in")).toBeUndefined();
    const reveal = find(bg, "reveal");
    expect(reveal && reveal.kind === "item" && reveal.disabled).toBe(true);
  });
  it("keeps Move to Trash, confirming with the server's name", () => {
    const trash = find(buildMenu({ path: "a/b.txt", dir: false }, mac, false, remote), "trash");
    expect(trash && trash.kind === "item" && trash.confirm).toEqual({
      title: "Move b.txt to the trash on dev-box?",
      body: "It goes to the trash of dev-box, not to the trash of this Mac. You can restore it from there.",
      action: "Move to trash on dev-box",
    });
  });
  it("says it in Spanish", () => {
    setLanguage("es");
    const reveal = find(buildMenu({ path: "a", dir: false }, mac, false, remote), "reveal");
    expect(reveal && reveal.kind === "item" && reveal.hint).toContain("dev-box");
  });
  it("leaves a local file's trash without a confirmation", () => {
    const trash = find(buildMenu({ path: "a", dir: false }, mac, false, null), "trash");
    expect(trash && trash.kind === "item" && trash.confirm).toBeUndefined();
  });
});

describe("menuScope", () => {
  it("keeps a local folder's caps and has no remote scope", () => {
    expect(menuScope("/Users/me/app", mac)).toEqual({ caps: mac, remote: null });
  });
  it("names the server of a remote folder and offers its trash, whatever this Mac's says", () => {
    const { caps, remote } = menuScope("remote://ab12cd34/srv/app", { ...mac, trash: false }, "dev-box");
    expect(remote).toEqual({ server: "dev-box" });
    expect(caps.trash).toBe(true);
    const ids = labels(buildMenu({ path: "a.txt", dir: false }, caps, false, remote));
    expect(ids).toContain("new-file");
    expect(ids).toContain("trash");
    expect(menuScope("remote://ab12cd34/srv/app", mac).remote).toEqual({ server: "ab12cd34" });
  });
});

describe("nameProblem", () => {
  it("accepts a plain name and refuses empty, dots, separators and taken names", () => {
    expect(nameProblem("main.go", ["a.go"])).toBe("");
    expect(nameProblem("  ")).not.toBe("");
    expect(nameProblem("..")).not.toBe("");
    expect(nameProblem("a/b")).not.toBe("");
    expect(nameProblem("a\\b")).not.toBe("");
    expect(nameProblem("a.go", ["a.go"])).toContain("already exists");
    expect(nameProblem("a.go", ["a.go"], "a.go")).toBe(""); // renaming to itself
  });
});

describe("the menu's words", () => {
  const texts = (items: MenuItem[]) => items.flatMap((i) => (i.kind === "sep" ? [] : [i.label]));
  it.each([
    ["en", ["New file", "New folder", "Copy", "Copy path", "Copy relative path", "Duplicate", "View file", "Open in browser", "Open in…", "Reveal in Finder", "Rename", "Move to Trash"]],
    ["es", ["Nuevo archivo", "Nueva carpeta", "Copiar", "Copiar ruta", "Copiar ruta relativa", "Duplicar", "Ver archivo", "Abrir en el navegador", "Abrir con…", "Mostrar en Finder", "Cambiar nombre", "Mover a la Papelera"]],
    ["pt", ["Novo arquivo", "Nova pasta", "Copiar", "Copiar caminho", "Copiar caminho relativo", "Duplicar", "Ver arquivo", "Abrir no navegador", "Abrir com…", "Mostrar no Finder", "Renomear", "Mover para a Lixeira"]],
  ] as [Lang, string[]][])("are %s's", (lang, want) => {
    setLanguage(lang);
    expect(texts(buildMenu({ path: "index.html", dir: false }, mac, false))).toEqual(want);
  });

  it.each([
    ["en", "The name is empty", "“a.go” already exists"],
    ["es", "El nombre está vacío", "“a.go” ya existe"],
    ["pt", "O nome está vazio", "“a.go” já existe"],
  ] as [Lang, string, string][])("say why a name is refused in %s", (lang, empty, taken) => {
    setLanguage(lang);
    expect(nameProblem(" ")).toBe(empty);
    expect(nameProblem("a.go", ["a.go"])).toBe(taken);
  });
});

describe("importSummary", () => {
  const item = (o: object) => ({ source: "", dest: "", renamed: false, skipped: [] as string[], error: "", ...o });
  it("says what a drop did, with plurals", () => {
    expect(importSummary({ items: [item({ dest: "a" })] })).toEqual({ text: "Copied 1 item", error: false });
    expect(
      importSummary({ items: [item({ dest: "a (1)", renamed: true, skipped: ["l1", "l2"] }), item({ dest: "b" }), item({ error: "denied" })] }),
    ).toEqual({ text: "Copied 2 items. Renamed to avoid overwriting: a (1). 2 symlinks left out. 1 failed: denied", error: true });
    expect(importSummary({ items: [] }).text).toBe("Nothing to copy");
  });
  it("says it in Spanish and Portuguese", () => {
    setLanguage("es");
    expect(importSummary({ items: [item({ dest: "a", skipped: ["l"] }), item({ dest: "b" })] }).text).toBe("Se copiaron 2 elementos. Se omitió 1 enlace simbólico");
    setLanguage("pt");
    expect(importSummary({ items: [item({ dest: "a" })] }).text).toBe("1 item copiado");
    expect(importSummary({ items: [] }).text).toBe("Nada para copiar");
  });
});

describe("isBrowsable", () => {
  it("is the types the file route serves as a page or an image", () => {
    expect(isBrowsable("a/index.html")).toBe(true);
    expect(isBrowsable("a/index.html.bak")).toBe(false);
    expect(isBrowsable("Makefile")).toBe(false);
  });
});

describe("paths", () => {
  it("splits and joins", () => {
    expect(dirOf("a/b/c.txt")).toBe("a/b");
    expect(dirOf("c.txt")).toBe("");
    expect(baseOf("a/b/c.txt")).toBe("c.txt");
    expect(absPath("/p/", "a/b")).toBe("/p/a/b");
    expect(absPath("/p", "")).toBe("/p");
  });
});
