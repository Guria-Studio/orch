import { useSyncExternalStore } from "react";
import { Events } from "@wailsio/runtime";
import { Updates } from "../bindings/github.com/Guria-Studio/orch/desktop";
import type { UpdateStatus } from "./models";
import { toastError } from "./toasts";

/** What the notice reads of an UpdateStatus. */
export type ReleaseFacts = Pick<UpdateStatus, "off" | "latest" | "url"> & { current?: string };

// The window's side of updates (updates.go, updateservice.go): the Go side asks
// GitHub about once a day, downloads and verifies a newer app, and says where
// that stands in the "update" event; the page only shows it and passes on what
// the person presses. One store for every place that reads it. Only a release
// page on github.com is ever opened from it.

/** Where the dismissed version is kept (this window's storage). */
export const UPDATE_DISMISSED_KEY = "orch.desktopUpdate.dismissed";
/** The version whose "was updated to" notice was dismissed. */
export const UPDATE_TOLD_KEY = "orch.desktopUpdate.told";
/** How often the page reads the Go side's answer, which costs no request. */
export const UPDATE_CHECK_MS = 60 * 1000;

/** The notice to show for a check's answer, or null: a newer app, not dismissed, with a github.com release page. */
export function updateNotice(u: ReleaseFacts | null | undefined, dismissed: string | null): { latest: string; url: string } | null {
  if (!u || u.off || !u.latest || !u.url) return null;
  if (dismissed === u.latest) return null;
  if (!u.url.startsWith("https://github.com/")) return null;
  return { latest: u.latest, url: u.url };
}

export type UpdatesApi = {
  Status: () => PromiseLike<UpdateStatus>;
  CheckNow: () => PromiseLike<UpdateStatus>;
  Download: () => PromiseLike<void>;
  Cancel: () => PromiseLike<void>;
  RestartNow: () => PromiseLike<void>;
  InstallAtQuit: (on: boolean) => PromiseLike<void>;
};

export type UpdateState = {
  status: UpdateStatus | null;
  /** The question before restarting is on screen. */
  confirm: boolean;
};

export type UpdateStore = {
  subscribe: (listener: () => void) => () => void;
  snapshot: () => UpdateState;
  refresh: () => Promise<void>;
  /** Settings' Check now; rejects when the call does. */
  check: () => Promise<UpdateStatus>;
  /** Downloads the release the person pressed for, and asks to restart when it is ready. */
  install: () => Promise<void>;
  cancel: () => void;
  /** With the download switch off: whether quitting installs the ready version. */
  installAtQuit: (on: boolean) => Promise<void>;
  ask: () => void;
  later: () => void;
  /** The person said yes: orch quits, installs and opens again. */
  restart: () => Promise<void>;
};

const EMPTY: UpdateState = { status: null, confirm: false };

export function createUpdateStore({ api, listen, fail }: { api: UpdatesApi; listen: (fn: (s: UpdateStatus) => void) => () => void; fail: (err: unknown) => void }): UpdateStore {
  const listeners = new Set<() => void>();
  let state = EMPTY;
  let stop: (() => void) | null = null;
  let heard = 0; // answers taken: one asked for before the latest is old
  let wanted = false; // the person pressed for a download

  const put = (next: UpdateState) => {
    state = next;
    listeners.forEach((l) => l());
  };
  const take = (status: UpdateStatus) => {
    if (!status) return;
    heard++;
    let confirm = state.confirm && (status.phase === "ready" || status.phase === "restarting");
    if (status.phase === "ready" && wanted) {
      wanted = false;
      confirm = true;
    } else if (status.phase === "error" || status.phase === "unavailable") wanted = false;
    put({ status, confirm });
  };
  const refresh = async () => {
    const at = heard;
    try {
      const status = await api.Status();
      if (at === heard && listeners.size) take(status);
    } catch (err) {
      console.warn("orch: the update status could not be read", err);
    }
  };
  const start = () => {
    let off = () => {};
    try {
      off = listen(take);
    } catch (err) {
      console.warn("orch: updates are not heard", err);
    }
    const id = setInterval(() => void refresh(), UPDATE_CHECK_MS);
    void refresh();
    return () => {
      off();
      clearInterval(id);
    };
  };

  return {
    subscribe: (listener) => {
      listeners.add(listener);
      stop ??= start();
      return () => {
        listeners.delete(listener);
        if (listeners.size) return;
        stop?.();
        stop = null;
        state = EMPTY;
        wanted = false;
      };
    },
    snapshot: () => state,
    refresh,
    check: async () => {
      const status = await api.CheckNow();
      take(status);
      return status;
    },
    install: async () => {
      wanted = true;
      try {
        await api.Download();
      } catch (err) {
        wanted = false;
        fail(err);
      }
      await refresh();
    },
    cancel: () => {
      wanted = false;
      void Promise.resolve(api.Cancel()).catch(fail);
    },
    installAtQuit: async (on) => {
      try {
        await api.InstallAtQuit(on);
      } catch (err) {
        fail(err);
      }
      await refresh();
    },
    ask: () => put({ ...state, confirm: true }),
    later: () => put({ ...state, confirm: false }),
    restart: async () => {
      try {
        await api.RestartNow();
      } catch (err) {
        fail(err);
      }
    },
  };
}

/** The window's updates. Each call reads the binding when it is made. */
export const updateStore = createUpdateStore({
  api: {
    Status: () => Updates.Status(),
    CheckNow: () => Updates.CheckNow(),
    Download: () => Updates.Download(),
    Cancel: () => Updates.Cancel(),
    RestartNow: () => Updates.RestartNow(),
    InstallAtQuit: (on) => Updates.InstallAtQuit(on),
  },
  listen: (fn) => Events.On("update", (e) => fn(e.data)),
  fail: toastError,
});

export const useUpdates = (): UpdateState => useSyncExternalStore(updateStore.subscribe, updateStore.snapshot);
