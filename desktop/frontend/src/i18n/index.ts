import { useSyncExternalStore } from "react";
import { en } from "./en";
import { es } from "./es";
import { pt } from "./pt";
import type { en as integration } from "./parts/integration";
import type { en as judge } from "./parts/judge";
import type { en as missing } from "./parts/missing";
import type { en as openModels } from "./parts/openModels";
import type { en as packages } from "./parts/packages";
import type { en as perms } from "./parts/perms";
import type { en as personal } from "./parts/personal";
import type { en as quit } from "./parts/quit";
import type { en as runfeed } from "./parts/runfeed";

// The app's languages, after the operator SPA's (web/src/i18n): en is the
// source dictionary, flat dotted keys grouped by the surface that reads them;
// es and pt are typed against its keys, so a missing or extra translation fails
// `tsc` instead of rendering a key. A plural message is { one, other } and
// picks by the `count` variable. No i18n dependency.
export type Plural = { one: string; other: string };
export type Dictionary = Record<keyof typeof en, string | Plural>;
// The dictionary's keys, and those a lazy chunk adds with it (addMessages).
export type MessageKey = keyof Dictionary | keyof typeof runfeed | keyof typeof missing | keyof typeof quit | keyof typeof packages | keyof typeof personal | keyof typeof openModels | keyof typeof integration | keyof typeof perms | keyof typeof judge;
export type Vars = Record<string, string | number>;

export type Lang = "en" | "es" | "pt";
/** What Settings saves: a language, or "system" to follow the OS. */
export type LanguagePref = "system" | Lang;
export const LANGS: readonly Lang[] = ["en", "es", "pt"];
export const LANGUAGE_PREFS: readonly LanguagePref[] = ["system", "en", "es", "pt"];
/** Each language named in itself, for the selector. */
export const LANGUAGE_NAMES: Record<Lang, string> = { en: "English", es: "Español", pt: "Português" };

type Messages = Partial<Record<MessageKey, string | Plural>>;
const DICTIONARIES: Record<Lang, Messages> = { en: { ...en }, es: { ...es }, pt: { ...pt } };

/** Adds the messages of a surface that loads on demand; until then t shows its keys as they are. */
export function addMessages(part: Record<Lang, Messages>) {
  for (const lang of LANGS) Object.assign(DICTIONARIES[lang], part[lang]);
}

// Spanish is neutral (no region); Portuguese is Brazil's.
const LOCALES: Record<Lang, string> = { en: "en-US", es: "es", pt: "pt-BR" };
// Lists keep the app's English style, "a, b and c", with no serial comma.
const LIST_LOCALES: Record<Lang, string> = { en: "en-GB", es: "es", pt: "pt-BR" };

const isLang = (s: unknown): s is Lang => s === "en" || s === "es" || s === "pt";

/** The language for a saved preference: a language as chosen; "system" (or anything else) the first of the OS's languages orch speaks, else English. */
export function resolveLanguage(pref: string | null | undefined, system: readonly string[]): Lang {
  if (isLang(pref)) return pref;
  for (const tag of system) {
    const base = tag.toLowerCase().split(/[-_]/)[0];
    if (isLang(base)) return base;
  }
  return "en";
}

/** The OS's languages, as the web view reports them (navigator.languages). */
export function systemLanguages(): readonly string[] {
  if (typeof navigator === "undefined") return [];
  return navigator.languages?.length ? navigator.languages : navigator.language ? [navigator.language] : [];
}

// The preference is saved by the Go side (desktop.json); this copy in the web
// view's storage only lets the first paint use it before the prefs arrive.
const STORAGE_KEY = "orch.language";
function readStoredPref(): string | null {
  try {
    return typeof localStorage === "undefined" ? null : localStorage.getItem(STORAGE_KEY);
  } catch {
    return null;
  }
}
function storePref(pref: LanguagePref) {
  try {
    if (typeof localStorage !== "undefined") localStorage.setItem(STORAGE_KEY, pref);
  } catch {
    // storage blocked: the Go side's copy is the one that lasts
  }
}

const listeners = new Set<() => void>();
const stored = readStoredPref();
let currentPref: LanguagePref = isLang(stored) ? stored : "system";
let current: Lang = resolveLanguage(currentPref, systemLanguages());
const setHtmlLang = () => {
  if (typeof document !== "undefined") document.documentElement.lang = LOCALES[current];
};
setHtmlLang();

export const getLanguage = (): Lang => current;
export const getLanguagePref = (): LanguagePref => currentPref;
/** The BCP 47 locale every Intl formatter uses for the current language. */
export const getLocale = (): string => LOCALES[current];

/** Switch language now and re-render every subscriber; no restart. */
export function setLanguage(lang: Lang) {
  if (lang === current) return;
  current = lang;
  setHtmlLang();
  listeners.forEach((l) => l());
}

/** Apply a saved preference ("system", "en", "es", "pt"; anything else is "system"). */
export function applyLanguagePref(pref: string | null | undefined) {
  currentPref = isLang(pref) ? pref : "system";
  storePref(currentPref);
  setLanguage(resolveLanguage(currentPref, systemLanguages()));
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

/** The current language; re-renders its component when it changes. */
export function useLanguage(): Lang {
  return useSyncExternalStore(subscribe, getLanguage, getLanguage);
}

/**
 * The plural form for n. English and Spanish use "one" for exactly 1; so does
 * Portuguese here, although CLDR's pt puts 0 in "one" too: Brazilian UIs write
 * "0 arquivos", not "0 arquivo".
 */
export function pluralForm(_lang: Lang, n: number): keyof Plural {
  return Math.abs(n) === 1 ? "one" : "other";
}

/** Whether key is in the dictionary (a code sent by the Go side may not be). */
export function hasKey(key: string): key is MessageKey {
  return Object.prototype.hasOwnProperty.call(DICTIONARIES.en, key);
}

/** Look a message up; `{name}` placeholders take vars, a plural message picks its form by vars.count. */
export function t(key: MessageKey, vars?: Vars): string {
  const entry: string | Plural | undefined = DICTIONARIES[current][key] ?? DICTIONARIES.en[key];
  // A key missing from the dictionary shows itself rather than crashing the page.
  if (entry === undefined) return key;
  let text = typeof entry === "string" ? entry : entry[pluralForm(current, Number(vars?.count ?? 0))];
  if (vars) for (const [name, value] of Object.entries(vars)) text = text.split(`{${name}}`).join(String(value));
  return text;
}

/**
 * A message the Go side sent as English text with a stable code beside it:
 * the code's translation (key `code.<code>`) when the dictionary has one,
 * else the Go side's own text.
 */
export function fromCode(code: string | undefined | null, fallback: string, vars?: Vars): string {
  const key = code ? `code.${code}` : "";
  return key && hasKey(key) ? t(key, vars) : fallback;
}

/** Hook form: re-renders its component when the language changes. */
export function useT() {
  useLanguage();
  return t;
}

// ---- Formatting ---------------------------------------------------------------

// Formatters are cheap to keep and costly to rebuild on every render.
const cache = new Map<string, unknown>();
function cached<T>(key: string, make: () => T): T {
  const k = `${current}|${key}`;
  let f = cache.get(k) as T | undefined;
  if (!f) {
    f = make();
    cache.set(k, f);
  }
  return f;
}

type Style = "long" | "short" | "narrow";
const toMs = (d: number | string | Date) => (d instanceof Date ? d.getTime() : typeof d === "string" ? Date.parse(d) : d);

// The unit a span reads best in: seconds under a minute, then minutes, hours, days.
function bestUnit(ms: number): { value: number; unit: "second" | "minute" | "hour" | "day" } {
  const s = Math.round(ms / 1000);
  const a = Math.abs(s);
  if (a < 60) return { value: s, unit: "second" };
  if (a < 3600) return { value: Math.trunc(s / 60), unit: "minute" };
  if (a < 86400) return { value: Math.trunc(s / 3600), unit: "hour" };
  return { value: Math.trunc(s / 86400), unit: "day" };
}

const unit = (n: number, u: string, display: Style = "narrow") =>
  cached(`unit:${u}:${display}`, () => new Intl.NumberFormat(getLocale(), { style: "unit", unit: u, unitDisplay: display })).format(n);

export const fmt = {
  number: (n: number, maxFraction = 2) => cached(`number:${maxFraction}`, () => new Intl.NumberFormat(getLocale(), { maximumFractionDigits: maxFraction })).format(n),
  /** 0.42 → "42%" / "42 %". */
  percent: (fraction: number) => cached("percent", () => new Intl.NumberFormat(getLocale(), { style: "percent", maximumFractionDigits: 0 })).format(fraction),
  /** US dollars, two decimals: "$1,234.50", "1234,50 US$", "US$ 1.234,50". */
  usd: (n: number) =>
    cached("usd", () => new Intl.NumberFormat(getLocale(), { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 2 })).format(n),
  /** A count with its unit, e.g. fmt.unit(5, "minute") → "5m" / "5min" / "5 min". */
  unit,
  /** A span as up to two units, compact: "12s", "2m 5s", "1h 2m" (es "2h 5min", pt "2 h 5 min"); undefined when it cannot be right. */
  duration(ms: number): string | undefined {
    if (!Number.isFinite(ms) || ms < 0) return undefined;
    const t = Math.floor(ms / 1000);
    if (t < 60) return unit(t, "second");
    if (t < 3600) {
      const m = Math.floor(t / 60);
      const s = t % 60;
      return s ? `${unit(m, "minute")} ${unit(s, "second")}` : unit(m, "minute");
    }
    if (t < 86400) {
      const h = Math.floor(t / 3600);
      const m = Math.floor((t % 3600) / 60);
      return m ? `${unit(h, "hour")} ${unit(m, "minute")}` : unit(h, "hour");
    }
    const d = Math.floor(t / 86400);
    const h = Math.floor((t % 86400) / 3600);
    return h ? `${unit(d, "day")} ${unit(h, "hour")}` : unit(d, "day");
  },
  /** when relative to now in the best unit, past or future: "3m ago", "in 2h" (es "hace 3 min", "dentro de 2 h"; pt "há 3 min", "em 2 h"). */
  relative(when: number | string | Date, now: number = Date.now(), style: Style = "narrow"): string {
    const ms = toMs(when);
    if (!Number.isFinite(ms)) return "";
    const { value, unit: u } = bestUnit(ms - now);
    return cached(`rel:${style}`, () => new Intl.RelativeTimeFormat(getLocale(), { numeric: "always", style })).format(value, u);
  },
  /** The weekday: "Wed" / "mié" / "qua." (short) or "Wednesday" (long). */
  weekday: (when: number | string | Date, style: "long" | "short" = "short") =>
    cached(`weekday:${style}`, () => new Intl.DateTimeFormat(getLocale(), { weekday: style })).format(new Date(toMs(when))),
  /** "Dec 2" / "2 dic" / "2 de dez.". */
  day: (when: number | string | Date) => cached("day", () => new Intl.DateTimeFormat(getLocale(), { month: "short", day: "numeric" })).format(new Date(toMs(when))),
  /** "Dec 2, 14:05", 24-hour clock. */
  dateTime: (when: number | string | Date) =>
    cached("dateTime", () => new Intl.DateTimeFormat(getLocale(), { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hourCycle: "h23" })).format(
      new Date(toMs(when)),
    ),
  /** "14:05", 24-hour clock. */
  time: (when: number | string | Date) =>
    cached("time", () => new Intl.DateTimeFormat(getLocale(), { hour: "2-digit", minute: "2-digit", hourCycle: "h23" })).format(new Date(toMs(when))),
  /** "a, b and c" / "a, b y c" (e before i-: "b e hizo") / "a, b e c". */
  list: (items: string[]) => cached("list", () => new Intl.ListFormat(LIST_LOCALES[current], { type: "conjunction" })).format(items),
};
