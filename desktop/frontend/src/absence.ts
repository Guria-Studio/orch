import { useEffect, useRef, useState } from "react";
import { watchLastSeen } from "./lastSeen";

// Which projects the person has been away from, for Home's card. It lives in
// the window, not on Home: time on a task's tab is not time away.

/** By project base. The entry is the key of what is read for it (shell/Away.tsx). */
export type Absence = ReadonlyMap<string, { since: number }>;

export function useAbsence(bases: readonly string[]): { absence: Absence | null; dismiss: () => void } {
  const [absence, setAbsence] = useState<Absence | null>(null);
  // Every base listed in this session: a server's project that drops off the
  // list was not left unseen, the window was open.
  const listed = useRef(new Set<string>());
  const key = [...new Set([...listed.current, ...bases])].sort().join("\n");
  useEffect(() => {
    listed.current = new Set(key.split("\n").filter(Boolean));
    if (!key) return;
    return watchLastSeen(key.split("\n"), (found) => {
      const next = new Map([...found].map(([base, since]) => [base, { since }]));
      // A project not named yet (a server that connects late) joins what is
      // shown; one named again is a new absence, which replaces it.
      setAbsence((shown) => (!shown || [...next.keys()].some((base) => shown.has(base)) ? next : new Map([...shown, ...next])));
    });
  }, [key]);
  // Read at once: what happens from now on was not while away.
  useEffect(() => {
    if (absence) void import("./shell/Away").then((m) => m.readAway(absence), () => {});
  }, [absence]);
  return { absence, dismiss: () => setAbsence(null) };
}
