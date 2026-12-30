import { describe, expect, it } from "vitest";
import type { Plural } from ".";

type Messages = Record<string, string | Plural>;
type Part = { en?: Messages; es?: Messages; pt?: Messages };

const parts = import.meta.glob<Part>("./parts/*.ts", { eager: true });

/** Every message of one language, as [part/key, text], minus the parts named. */
function messages(lang: keyof Part, skip: string[] = []): [string, string][] {
  return Object.entries(parts).flatMap(([file, part]) =>
    skip.some((s) => file.endsWith(`/${s}.ts`))
      ? []
      : Object.entries(part[lang] ?? {}).flatMap(([key, v]) => (typeof v === "string" ? [v] : [v.one, v.other]).map((text): [string, string] => [`${file.slice(8, -3)}/${key}`, text])),
  );
}

// Spanish addresses the reader as "tú". These are the words that end like a
// voseo form and are not one; a new future tense ("abrirá") goes here too.
const NOT_VOSEO = new Set(
  "además ahí allá allí aquí así atrás café caché creará dé demás después detrás ejecutará enviará está estás esté gastará habrá interés jamás más mostrará moverá ofrecerá país podrá preguntará qué quedará quizás reintentará restaurará revisará sé será sí también través verás volverá".split(" "),
);
const VOSEO_ENDING = /(?:[áéí]|[áéí]s)$/;
// An imperative with its pronoun carries an accent in "tú" (guárdalo), none in voseo (guardalo).
const VOSEO_PRONOUN = /^(?:abri|acepta|actualiza|agrega|apaga|aproba|cambia|conecta|copia|deja|denega|descarga|detene|elimina|elegi|escribi|guarda|instala|move|pasa|pedi|permiti|pone|proba|quita|reconecta|revisa|usa)(?:lo|la|los|las|le|me)$|^(?:acorda|avisa|fija)(?:te|me)$/;

const isVoseo = (word: string) => word === "vos" || word === "sos" || word === "acá" || VOSEO_PRONOUN.test(word) || (VOSEO_ENDING.test(word) && !NOT_VOSEO.has(word));

describe("Spanish", () => {
  it("tells a voseo form from a tú one", () => {
    for (const w of ["podés", "tenés", "elegí", "escribí", "revisá", "poné", "vos", "acá", "guardalo", "fijate"]) expect([w, isVoseo(w)]).toEqual([w, true]);
    for (const w of ["puedes", "elige", "revisa", "guárdalo", "está", "verás", "aquí"]) expect([w, isVoseo(w)]).toEqual([w, false]);
  });

  it("uses tú everywhere", () => {
    // perms.ts is changed separately.
    const bad = messages("es", ["perms"]).flatMap(([key, text]) => (text.toLowerCase().match(/\p{L}+/gu) ?? []).filter(isVoseo).map((w) => `${key}: ${w}`));
    expect(bad).toEqual([]);
  });
});

// One name for each thing: what each language calls it, and the other names
// that must not come back.
describe("one name for each thing", () => {
  // Command names, code and file names are not prose.
  const prose = (text: string) => text.replace(/`[^`]*`|orch (?:run|upgrade|approve|doctor)|typecheck, test|\{[a-zA-Z_]+\}/g, " ");
  const found = (lang: "es" | "pt", banned: RegExp) => messages(lang, ["perms"]).flatMap(([key, text]) => (prose(text).match(banned) ?? []).map((w) => `${key}: ${w}`));

  it.each<[string, RegExp]>([
    ["agregar", /(?<!\p{L})añad\p{L}*/giu],
    ["fusionar", /(?<!\p{L})(?:merg\p{L}*|uni(?:r|ó|do|da|dos|das|ón)|integra(?:r|da|do)?)(?!\p{L})/giu],
    ["este Mac / servidor", /(?<!\p{L})(?:computadoras?|máquinas?|esta Mac|Mac local)(?!\p{L})/giu],
    ["ejecución", /(?<!\p{L})(?:runs?|corridas?)(?!\p{L})/giu],
    ["prueba", /(?<!\p{L}|\.)tests?(?!\p{L})/giu],
    ["costo, atascado", /(?<!\p{L})(?:coste|trabad[oa])(?!\p{L})/giu],
  ])("es says %s", (_, banned) => expect(found("es", banned)).toEqual([]));

  it.each<[string, RegExp]>([
    ["adicionar", /(?<!\p{L})acrescent\p{L}*/giu],
    ["mesclar", /(?<!\p{L})(?:merg\p{L}*|uni(?:r|u|do|da|dos|das|ão)|junção|integra(?:r|da|do)?)(?!\p{L})/giu],
    ["este Mac / servidor", /(?<!\p{L})(?:computador(?:es)?|máquinas?|Mac local)(?!\p{L})/giu],
    ["execução", /(?<!\p{L})(?:runs?|corridas?|rodadas?)(?!\p{L})/giu],
  ])("pt says %s", (_, banned) => expect(found("pt", banned)).toEqual([]));

  // A task's state reads the same in the list, the board, its page and every count.
  const all = (lang: "en" | "es" | "pt") => new Map(messages(lang));
  it.each<[string, string, string, string, string[]]>([
    ["In progress", "En curso", "Em andamento", "in progress", ["tasks/tasks.status.in_progress", "tasks/tasks.summary.running", "shell/shell.status.running", "shell/shell.overview.in_progress", "openModels/delivery.open.tasks", "statusbar/statusbar.switch.tasks_hint"]],
    ["Done", "Hecha", "Concluída", "done", ["tasks/tasks.status.done", "tasks/tasks.summary.done", "tasks/tasks.show_done", "shell/shell.status.done", "shell/shell.overview.done", "home/home.away.done", "openModels/delivery.pays.finished", "statusbar/statusbar.switch.tasks_hint"]],
    ["Stalled", "Atascado", "Travado", "stalled", ["agentsPanel/agentsPanel.attention.reason.stalled", "rows/rows.task.stalled"]],
  ])("calls a task %s, %s, %s", (_, es, pt, en, keys) => {
    for (const key of keys) {
      for (const [lang, word] of [["en", en], ["es", es.slice(0, -1)], ["pt", pt.slice(0, -1)]] as const) {
        expect([lang, key, all(lang).get(key)?.toLowerCase()]).toEqual([lang, key, expect.stringContaining(word.toLowerCase())]);
      }
    }
  });
});

// Words that stay in English: commit, push, pull request/PR, prompt, token,
// diff, log, chat, worktree, glob, checkout, names of products and commands,
// and keys. These have a word of their own.
describe("no English left", () => {
  const prose = (text: string) => text.replace(/`[^`]*`|orch run|Open Code Review|\.github\/workflows|\{[a-zA-Z_]+\}|\(frontmatter\)/g, " ");
  const found = (lang: "es" | "pt", banned: RegExp) => messages(lang, ["perms"]).flatMap(([key, text]) => (prose(text).match(banned) ?? []).map((w) => `${key}: ${w}`));
  const both = "checks?|jobs?|workflows?|pipeline|tier|slots?|hunks?|upstream|forge|preset|dispatch|rate limit|endpoint|daemon|checksum|frontmatter|smoke|verify";

  it.each<["es" | "pt", string]>([
    ["es", `${both}|carpeta home`],
    ["pt", `${both}|offline|pasta home|lock(?!\\))`],
  ])("in %s", (lang, words) => expect(found(lang, new RegExp(`(?<![\\p{L}./_-])(?:${words})(?![\\p{L}_-])`, "giu"))).toEqual([]));
});
