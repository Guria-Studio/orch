import { afterEach, describe, expect, it } from "vitest";
import { en } from "./en";
import { es } from "./es";
import * as missing from "./parts/missing";
import * as openModels from "./parts/openModels";
import * as packages from "./parts/packages";
import * as perms from "./parts/perms";
import * as personal from "./parts/personal";
import * as integration from "./parts/integration";
import * as quit from "./parts/quit";
import * as runfeed from "./parts/runfeed";
import { pt } from "./pt";
import { applyLanguagePref, fmt, fromCode, getLanguage, getLanguagePref, getLocale, resolveLanguage, setLanguage, t, type Lang, type MessageKey, type Plural } from ".";

afterEach(() => setLanguage("en"));

const forms = (v: string | Plural) => (typeof v === "string" ? [v] : [v.one, v.other]);
const placeholders = (v: string | Plural) => [...new Set(forms(v).join(" ").match(/\{[a-zA-Z_]+\}/g) ?? [])].sort();

describe("the dictionaries", () => {
  it("English has no empty message", () => {
    for (const [key, v] of Object.entries({ ...en, ...runfeed.en, ...missing.en, ...quit.en, ...packages.en, ...personal.en, ...openModels.en, ...integration.en, ...perms.en })) for (const f of forms(v)) expect([key, f.trim().length > 0]).toEqual([key, true]);
  });

  // tsc already refuses a missing or extra key; this also catches a
  // translation that dropped or renamed a {placeholder}, or that is empty.
  // The run feed's, the missing folder's and the quit question's messages load with their views,
  // outside the dictionary.
  type Messages = Record<string, string | Plural>;
  describe.each<[string, Messages, Messages]>([
    ["es", es, en],
    ["pt", pt, en],
    ["runfeed es", runfeed.es, runfeed.en],
    ["runfeed pt", runfeed.pt, runfeed.en],
    ["missing es", missing.es, missing.en],
    ["packages es", packages.es, packages.en],
    ["packages pt", packages.pt, packages.en],
    ["personal es", personal.es, personal.en],
    ["openModels es", openModels.es, openModels.en],
    ["openModels pt", openModels.pt, openModels.en],
    ["personal pt", personal.pt, personal.en],
    ["integration es", integration.es, integration.en],
    ["integration pt", integration.pt, integration.en],
    ["missing pt", missing.pt, missing.en],
    ["quit es", quit.es, quit.en],
    ["perms es", perms.es, perms.en],
    ["perms pt", perms.pt, perms.en],
    ["quit pt", quit.pt, quit.en],
  ])("%s", (_, dict, source) => {
    it("has exactly English's keys", () => {
      expect(Object.keys(dict).sort()).toEqual(Object.keys(source).sort());
    });
    it("keeps each message's placeholders and plural shape, and leaves none empty", () => {
      for (const key of Object.keys(source)) {
        const v = dict[key];
        expect([key, placeholders(v)]).toEqual([key, placeholders(source[key])]);
        expect([key, typeof v]).toEqual([key, typeof source[key]]);
        for (const f of forms(v)) expect([key, f.trim().length > 0]).toEqual([key, true]);
      }
    });
  });
});

describe("the rail's Projects toggle", () => {
  it("rail.projects.hide and rail.projects.show exist in en, es and pt", () => {
    expect([en["rail.projects.hide"], en["rail.projects.show"]]).toEqual(["Hide projects panel", "Show projects panel"]);
    expect([es["rail.projects.hide"], es["rail.projects.show"]]).toEqual(["Ocultar panel de proyectos", "Mostrar panel de proyectos"]);
    expect([pt["rail.projects.hide"], pt["rail.projects.show"]]).toEqual(["Ocultar painel de projetos", "Mostrar painel de projetos"]);
  });

  it("no rail message carries a shortcut in its text", () => {
    for (const dict of [en, es, pt]) for (const [key, v] of Object.entries(dict)) if (key.startsWith("rail.")) expect([key, String(v).includes("⌘")]).toEqual([key, false]);
  });
});

describe("t", () => {
  it("fills every {placeholder}", () => {
    expect(t("settings.language.system_is", { language: "Español" })).toBe("System (Español)");
  });

  it("returns a key it does not know as-is", () => {
    expect(t("no.such.key" as MessageKey)).toBe("no.such.key");
  });

  it.each([
    ["en", ["0 files", "1 file", "2 files", "1000 files"]],
    ["es", ["0 archivos", "1 archivo", "2 archivos", "1000 archivos"]],
    // Brazilian usage, not CLDR's pt (which puts 0 in "one").
    ["pt", ["0 arquivos", "1 arquivo", "2 arquivos", "1000 arquivos"]],
  ] as [Lang, string[]][])("picks %s's plural form for 0, 1, 2 and many", (lang, want) => {
    setLanguage(lang);
    expect([0, 1, 2, 1000].map((count) => t("common.files", { count }))).toEqual(want);
  });
});

describe("fromCode", () => {
  it("falls back to the Go side's text for no code, or one the dictionary lacks", () => {
    expect(fromCode(undefined, "the folder is not a git repository")).toBe("the folder is not a git repository");
    expect(fromCode("no.such_code", "as sent")).toBe("as sent");
  });
});

describe("resolveLanguage", () => {
  it("takes a chosen language as is", () => {
    expect(resolveLanguage("pt", ["es-AR", "en"])).toBe("pt");
    expect(resolveLanguage("en", ["es-ES"])).toBe("en");
  });

  it("follows the system for system: es* → es, pt* → pt, the first it speaks", () => {
    expect(resolveLanguage("system", ["es-419"])).toBe("es");
    expect(resolveLanguage("system", ["pt-PT"])).toBe("pt");
    expect(resolveLanguage("system", ["fr-FR", "pt_BR", "es"])).toBe("pt");
    expect(resolveLanguage(undefined, ["ES-mx"])).toBe("es");
    expect(resolveLanguage("klingon", ["es"])).toBe("es");
  });

  it("falls back to English", () => {
    expect(resolveLanguage("system", ["fr", "de-DE"])).toBe("en");
    expect(resolveLanguage("system", [])).toBe("en");
  });
});

describe("applyLanguagePref", () => {
  it("switches every message now, sets <html lang>, and treats an unknown value as system", () => {
    const doc = { documentElement: { lang: "" } };
    (globalThis as { document?: unknown }).document = doc;
    try {
      applyLanguagePref("pt");
      expect([getLanguage(), getLanguagePref(), getLocale(), doc.documentElement.lang]).toEqual(["pt", "pt", "pt-BR", "pt-BR"]);
      expect(t("common.cancel")).toBe("Cancelar");
      expect(t("common.save")).toBe("Salvar");
      applyLanguagePref("es");
      expect([t("common.save"), doc.documentElement.lang]).toEqual(["Guardar", "es"]);
      applyLanguagePref("bogus");
      expect(getLanguagePref()).toBe("system");
    } finally {
      delete (globalThis as { document?: unknown }).document;
    }
  });
});

describe("fmt", () => {
  const now = Date.parse("2026-12-02T12:00:00Z");
  const each = (f: () => string) =>
    (["en", "es", "pt"] as Lang[]).map((l) => {
      setLanguage(l);
      return f().replace(/ | /g, " ");
    });

  it("formats US dollars in each locale", () => {
    expect(each(() => fmt.usd(1234.5))).toEqual(["$1,234.50", "1234,50 US$", "US$ 1.234,50"]);
  });

  it("says a past and a future time relative to now", () => {
    expect(each(() => fmt.relative(now - 3 * 60_000, now))).toEqual(["3m ago", "hace 3 min", "há 3 min."]);
    expect(each(() => fmt.relative(now + 2 * 3600_000, now))).toEqual(["in 2h", "dentro de 2 h", "em 2 h"]);
    expect(each(() => fmt.relative(now - 2 * 86400_000, now, "long"))).toEqual(["2 days ago", "hace 2 días", "há 2 dias"]);
  });

  it("names the weekday", () => {
    const wed = new Date(2026, 11, 2, 12);
    expect(each(() => fmt.weekday(wed))).toEqual(["Wed", "mié", "qua."]);
    expect(each(() => fmt.weekday(wed, "long"))).toEqual(["Wednesday", "miércoles", "quarta-feira"]);
  });

  it("writes a span in up to two units", () => {
    expect(each(() => fmt.duration(125_000) ?? "")).toEqual(["2m 5s", "2min 5s", "2 min 5 s"]);
    expect(each(() => fmt.duration(3_720_000) ?? "")).toEqual(["1h 2m", "1h 2min", "1 h 2 min"]);
    expect(fmt.duration(-1)).toBeUndefined();
  });

  it("joins a list the language's way", () => {
    expect(each(() => fmt.list(["a", "b", "c"]))).toEqual(["a, b and c", "a, b y c", "a, b e c"]);
    setLanguage("es");
    expect(fmt.list(["leyó 3 archivos", "buscó 2 veces"])).toBe("leyó 3 archivos y buscó 2 veces");
    expect(fmt.list(["leyó 3 archivos", "hizo 2 búsquedas"])).toBe("leyó 3 archivos e hizo 2 búsquedas");
    expect(fmt.list(["editó 1 archivo", "inspeccionó 2"])).toBe("editó 1 archivo e inspeccionó 2");
  });

  it("groups numbers and percents per locale", () => {
    expect(each(() => fmt.number(12345.678))).toEqual(["12,345.68", "12.345,68", "12.345,68"]);
    expect(each(() => fmt.percent(0.42))).toEqual(["42%", "42 %", "42%"]);
  });
});
