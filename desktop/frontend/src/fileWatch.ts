// The window's one poller over Files.Fresh: what is on screen registers here,
// and one timer asks, one call per folder, which of it changed on disk. Nothing
// runs with nothing registered or with the window hidden.
import { Files } from "../bindings/github.com/Guria-Studio/orch/desktop";
import type { FreshRequest, FreshResult } from "./models";
import { realScheduler, type Scheduler } from "./toasts";

export const FRESH_POLL_MS = 2_000;
/** How long a root whose call failed is left alone: doubled for each failure in a row, up to the most. */
export const FRESH_RETRY_MS = 10_000;
export const FRESH_RETRY_MAX_MS = 300_000;
/** The most files and folders of one call, the same as in Go (local.MaxFreshFiles, MaxFreshDirs). */
export const FRESH_FILES = 32;
export const FRESH_DIRS = 256;

export type Visibility = { visible(): boolean; onChange(fn: () => void): () => void };
export type Fresh = (root: string, req: FreshRequest) => PromiseLike<FreshResult>;

type FileSub = {
  held: () => string; // the version the tab shows now; "" when it has none to compare
  on: (what: "changed" | "gone") => void;
  base?: string; // the stamp this watcher last took as its own, for when held() is ""
  toldGone: boolean;
};
type DirSub = { onChanged: () => void };
type Item<S> = { stamp: string; misses: number; subs: Set<S> };
// skipFiles: the last call ran out of time on the files, so the next one asks about folders alone.
type Root = { files: Map<string, Item<FileSub>>; dirs: Map<string, Item<DirSub>>; retry?: () => void; skipFiles?: boolean };
type Sent<S> = Map<string, Item<S>>;

// A trailing "~" says only that the stamp is young; the file is the same.
const bare = (stamp: string) => stamp.replace(/~$/, "");

// A watcher's own code failing must not stop the poller, nor the items after it.
function guarded<T>(fn: () => T): T | undefined {
  try {
    return fn();
  } catch (err) {
    console.error(err);
  }
}

// The items a call looked at go to the end, so the next call starts after them
// and each gets its turn. By one when it looked at none, so that an item that
// takes all of a call's time cannot hold the rest.
function moveOn<S>(map: Map<string, Item<S>>, sent: Sent<S>, seen: number) {
  for (const [path, item] of [...sent].slice(0, seen || 1)) {
    if (map.get(path) !== item) continue;
    map.delete(path);
    map.set(path, item);
  }
}

export function createFileWatch({ fresh, scheduler, visibility }: { fresh: Fresh; scheduler: Scheduler; visibility: Visibility }) {
  const roots = new Map<string, Root>();
  // Roots whose call has not answered; kept apart from roots, so registering again does not ask twice.
  const inFlight = new Set<string>();
  // Failed calls in a row per root, also kept apart: a call that hangs on the
  // other side holds a connection's slot, so registering again must not ask sooner.
  const failures = new Map<string, number>();
  let timer: (() => void) | undefined;
  let unwatchVisibility: (() => void) | undefined;

  const poll = (key: string) => {
    const root = roots.get(key);
    if (!root || root.retry || inFlight.has(key)) return;
    const skip = root.skipFiles && root.dirs.size > 0;
    const files: Sent<FileSub> = new Map(skip ? [] : [...root.files].slice(0, FRESH_FILES));
    const dirs: Sent<DirSub> = new Map([...root.dirs].slice(0, FRESH_DIRS));
    const req: FreshRequest = {
      files: [...files].map(([path, item]) => {
        const [first] = item.subs;
        // Go answers by the stamp alone, so a version that cannot be had is no loss.
        return { path, version: guarded(first.held) ?? "", stamp: item.stamp };
      }),
      dirs: [...dirs].map(([path, item]) => ({ path, stamp: item.stamp })),
    };
    inFlight.add(key);
    let call: Promise<FreshResult>;
    try {
      call = Promise.resolve(fresh(key, req));
    } catch (err) {
      call = Promise.reject(err);
    }
    call.then(
      (res) => {
        inFlight.delete(key);
        failures.delete(key);
        answered(key, files, dirs, res);
      },
      () => {
        inFlight.delete(key);
        failed(key);
      },
    );
  };

  const answered = (key: string, files: Sent<FileSub>, dirs: Sent<DirSub>, res: FreshResult) => {
    for (const change of res?.files ?? []) {
      const item = files.get(change.path);
      // Unregistered meanwhile (or registered anew): the answer is dropped.
      if (!item || roots.get(key)?.files.get(change.path) !== item) continue;
      if (change.gone) {
        item.stamp = ""; // asked about until it is back
        // Many tools save by writing a new file and renaming it: one miss is not a deletion.
        if (++item.misses < 2) continue;
        for (const sub of [...item.subs]) {
          if (sub.toldGone) continue;
          sub.toldGone = true;
          guarded(() => sub.on("gone"));
        }
        continue;
      }
      item.misses = 0;
      let allHold = true;
      for (const sub of [...item.subs]) {
        const held = guarded(sub.held);
        if (held === undefined) {
          allHold = false; // ask again: it has not heard this one
          continue;
        }
        const back = sub.toldGone;
        sub.toldGone = false;
        // With no version to compare, the stamp is all there is. A first one still young ("~") may be
        // of an edit made after the tab loaded the file.
        const moved = held ? change.version !== held : sub.base === undefined ? change.stamp !== bare(change.stamp) : bare(sub.base) !== bare(change.stamp);
        // A read that fails leaves held() where it was: the stamp is not kept, and the next tick says it again.
        if (held && change.version !== held) allHold = false;
        sub.base = change.stamp;
        if (back || moved) guarded(() => sub.on("changed"));
      }
      if (allHold) item.stamp = change.stamp;
    }
    for (const change of res?.dirs ?? []) {
      const item = dirs.get(change.path);
      if (!item || roots.get(key)?.dirs.get(change.path) !== item) continue;
      if (change.gone) {
        item.stamp = ""; // its parent's change removes the row
        continue;
      }
      item.stamp = change.stamp;
      for (const sub of [...item.subs]) guarded(sub.onChanged);
    }
    const root = roots.get(key);
    if (!root) return;
    // Only after a call that carried files, so they are never left out twice in a row.
    root.skipFiles = files.size > 0 && dirs.size > 0 && res?.dirsSeen === 0;
    moveOn(root.files, files, res?.filesSeen);
    moveOn(root.dirs, dirs, res?.dirsSeen);
  };

  // No toast: an older server has no such call, and a lost one says so itself.
  const failed = (key: string) => {
    const before = failures.get(key) ?? 0;
    failures.set(key, before + 1);
    const root = roots.get(key);
    if (!root || !visibility.visible()) return;
    // The wait only ends here: the next tick asks.
    root.retry = scheduler.after(Math.min(FRESH_RETRY_MS * 2 ** before, FRESH_RETRY_MAX_MS), () => (root.retry = undefined));
  };

  const askAll = () => {
    for (const key of roots.keys()) poll(key);
  };

  const arm = () => {
    if (timer || !roots.size || !visibility.visible()) return;
    timer = scheduler.after(FRESH_POLL_MS, () => {
      timer = undefined;
      arm();
      askAll();
    });
  };

  const rest = () => {
    timer?.();
    timer = undefined;
    for (const root of roots.values()) {
      root.retry?.();
      root.retry = undefined;
    }
  };

  const shownOrHidden = () => {
    if (!visibility.visible()) return rest();
    arm();
    askAll();
  };

  function watch<S>(key: string, path: string, of: (root: Root) => Map<string, Item<S>>, sub: S) {
    const first = !roots.size;
    if (first) unwatchVisibility = visibility.onChange(shownOrHidden);
    let root = roots.get(key);
    if (!root) roots.set(key, (root = { files: new Map(), dirs: new Map() }));
    const map = of(root);
    let item = map.get(path);
    if (item) {
      // The new watcher has not heard the kept stamp: ask without it.
      item.stamp = "";
    } else {
      map.set(path, (item = { stamp: "", misses: 0, subs: new Set() }));
    }
    item.subs.add(sub);
    if (first && visibility.visible()) {
      arm();
      poll(key);
    }
    const mine = item;
    const home = root;
    return () => {
      if (!mine.subs.delete(sub) || mine.subs.size) return;
      map.delete(path);
      if (home.files.size || home.dirs.size) return;
      home.retry?.();
      roots.delete(key);
      if (roots.size) return;
      rest();
      unwatchVisibility?.();
    };
  }

  return {
    /** Calls onChanged when path's listing changed, and at the first answer. Returns how to stop. */
    watchDir: (root: string, path: string, onChanged: () => void) => watch(root, path, (r) => r.dirs, { onChanged }),
    /** Says "changed" when path is not the version held() gives, "gone" when it was deleted. Returns how to stop. */
    watchFile: (root: string, path: string, held: () => string, on: (what: "changed" | "gone") => void) => watch<FileSub>(root, path, (r) => r.files, { held, on, toldGone: false }),
  };
}

export const fileWatch = createFileWatch({
  fresh: (root, req) => Files.Fresh(root, req),
  scheduler: realScheduler,
  visibility: {
    visible: () => document.visibilityState !== "hidden",
    onChange(fn) {
      document.addEventListener("visibilitychange", fn);
      return () => document.removeEventListener("visibilitychange", fn);
    },
  },
});
