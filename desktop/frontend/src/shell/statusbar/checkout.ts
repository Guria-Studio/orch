import { useEffect, useState } from "react";
import { Files } from "../../../bindings/github.com/Guria-Studio/orch/desktop";

// What the footer's branch item reads: the active folder's branch and whether
// it is a linked worktree or the main checkout (Files.Checkout's answer).
export type Checkout = { Branch: string; Repo: boolean; Worktree: boolean };

export const CHECKOUT_POLL_MS = 60_000;

// `remote` is true for a folder on a server (its host answers, not this Mac).
// A local folder is read when it becomes active, on `refreshKey`, when the
// window gains focus and every 60 s; a remote one only on the first two, so
// the footer never sends a request over SSH on a timer (D5). A failed read
// answers null, silently (NFR-7). `enabled` false makes no call.
export function useCheckout(root: string, remote: boolean, enabled: boolean, refreshKey: number): Checkout | null {
  const [last, setLast] = useState<{ root: string; value: Checkout | null } | null>(null);
  const [tick, setTick] = useState(0);
  const active = enabled && root !== "";
  const polled = active && !remote;

  useEffect(() => {
    if (!polled) return;
    const bump = () => setTick((n) => n + 1);
    const id = setInterval(bump, CHECKOUT_POLL_MS);
    window.addEventListener("focus", bump);
    return () => {
      clearInterval(id);
      window.removeEventListener("focus", bump);
    };
  }, [polled, root]);

  useEffect(() => {
    if (!active) return;
    let live = true;
    // The call sits inside the promise chain so a throw (a binding missing, the
    // window closing) is a failed read like any other.
    Promise.resolve()
      .then(() => Files.Checkout(root))
      .then(
        (value) => live && setLast({ root, value }),
        () => live && setLast({ root, value: null }),
      );
    return () => {
      live = false;
    };
  }, [active, root, refreshKey, tick]);

  if (!active || !last || last.root !== root) return null;
  return last.value;
}
