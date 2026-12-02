import { useEffect, useState } from "react";
import { Vault } from "../bindings/github.com/Guria-Studio/orch/desktop";
import type { VaultStatus } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import { resolveTaskLink, taskLabels, type TaskLink } from "./vaultTask";

// Whether a vault is set up, asked of the Go side without a request to the
// site (Vault.Status reads settings only) and remembered a few seconds, so
// a page of messages or a task page does not ask once each. Never throws.
const TTL_MS = 10_000;
let cache: { at: number; value: Promise<VaultStatus | null> } | null = null;

// The whole status (configured, what the last check said), behind the same
// cache; null when the Go side could not be asked.
export function vaultStatus(): Promise<VaultStatus | null> {
  const now = Date.now();
  if (!cache || now - cache.at > TTL_MS) {
    cache = {
      at: now,
      value: Vault.Status().then(
        (s) => s ?? null,
        () => null,
      ),
    };
  }
  return cache.value;
}

export function vaultConfigured(): Promise<boolean> {
  return vaultStatus().then((s) => !!s?.configured);
}

// The status for something always on screen (the sidebar): read once, then
// again when the window regains focus, still through the cache above.
export function useVaultStatus(): VaultStatus | null {
  const [st, setSt] = useState<VaultStatus | null>(null);
  useEffect(() => {
    let live = true;
    const load = () => void vaultStatus().then((s) => live && setSt(s));
    load();
    window.addEventListener("focus", load);
    return () => {
      live = false;
      window.removeEventListener("focus", load);
    };
  }, []);
  return st;
}

export function useVaultConfigured(): boolean {
  const [on, setOn] = useState(false);
  useEffect(() => {
    let live = true;
    void vaultConfigured().then((v) => live && setOn(v));
    return () => {
      live = false;
    };
  }, []);
  return on;
}

// A task's link into the vault, looked up once per task and remembered for
// the session; a failed lookup is a search, never an error on the page.
const links = new Map<string, Promise<TaskLink>>();

export function taskVaultLink(specRef: string | undefined, title: string): Promise<TaskLink> {
  const key = JSON.stringify([specRef ?? "", title]);
  let p = links.get(key);
  if (!p) {
    p = resolveTaskLink(taskLabels(specRef, title), title, (label) => Vault.MatchNote(label));
    links.set(key, p);
  }
  return p;
}
