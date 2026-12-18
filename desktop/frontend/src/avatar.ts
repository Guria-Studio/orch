import type { Avatar } from "./sidebarModel";

// Skeleton: the first two letters, upper-cased, hue 0 (F13.2 fills the
// initials rule and the hue palette).
export function avatar(name: string): Avatar {
  return { initials: name.slice(0, 2).toUpperCase(), hue: 0 };
}
