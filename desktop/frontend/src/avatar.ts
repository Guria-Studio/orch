import type { Avatar } from "./sidebarModel";

// Hues (degrees) that read with white text at the avatar's saturation and
// lightness. The hash of a name picks one by index, so a change to this list
// or to the hash recolours every project: avatar.test.ts pins two names.
export const AVATAR_HUES: readonly number[] = [8, 24, 38, 142, 162, 188, 205, 222, 250, 275, 300, 330];

// FNV-1a, 32 bit, over the name's UTF-8 bytes.
function fnv1a(name: string): number {
  let h = 0x811c9dc5;
  for (const b of new TextEncoder().encode(name)) {
    h ^= b;
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return h >>> 0;
}

// Words of a name: split on - _ . space and on a lower-to-upper boundary.
function words(name: string): string[] {
  return name
    .replace(/(\p{Ll})(\p{Lu})/gu, "$1 $2")
    .split(/[-_. ]+/)
    .filter((w) => w !== "");
}

export function avatar(name: string): Avatar {
  const ws = words(name);
  const letters = (s: string) => [...s];
  const initials = ws.length >= 2 ? letters(ws[0])[0] + letters(ws[1])[0] : letters(name).slice(0, 2).join("");
  return { initials: initials.toUpperCase(), hue: AVATAR_HUES[fnv1a(name) % AVATAR_HUES.length] };
}
