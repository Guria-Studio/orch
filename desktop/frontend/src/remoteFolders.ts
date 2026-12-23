import { useSyncExternalStore } from "react";
import { Servers } from "../bindings/github.com/Guria-Studio/orch/desktop";
import type { RemoteFolder } from "./hosts";

// The server folders this Mac added (desktop.json remoteFolders), as the
// sidebar lists them under their server. Read from Servers.Folders once at
// start and again after anything that changes them: a folder added with the
// remote folder picker, a server removed (its folders go with it). One store
// for the window; the loader is injected so tests need no Go side.

export type RemoteFoldersStore = {
  get: () => readonly RemoteFolder[];
  subscribe: (listener: () => void) => () => void;
  /** Reads the list again; a failed read keeps the last one and rejects. */
  reload: () => Promise<void>;
};

/** What the store holds until its first read; a list read and empty is another array. */
export const NOT_READ: readonly RemoteFolder[] = [];

export function createRemoteFolders(load: () => Promise<RemoteFolder[] | null>): RemoteFoldersStore {
  let list = NOT_READ;
  let asked = 0; // a reload answered after a later one is dropped
  const listeners = new Set<() => void>();
  return {
    get: () => list,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    async reload() {
      const mine = ++asked;
      const next = (await load()) ?? [];
      if (mine !== asked) return;
      list = next;
      listeners.forEach((l) => l());
    },
  };
}

export const remoteFolders = createRemoteFolders(() => Servers.Folders());

/** The saved server folders, kept current by remoteFolders.reload. */
export function useRemoteFolders(store: RemoteFoldersStore = remoteFolders): readonly RemoteFolder[] {
  return useSyncExternalStore(store.subscribe, store.get);
}
