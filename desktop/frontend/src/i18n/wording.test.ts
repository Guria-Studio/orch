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
