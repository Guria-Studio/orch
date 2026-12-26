// The window's one poller over Files.Fresh: what is on screen registers here,
// and one timer asks, one call per folder, which of it changed on disk. Nothing
// runs with nothing registered or with the window hidden.
import { Files } from "../bindings/github.com/Guria-Studio/orch/desktop";
import type { FreshRequest, FreshResult } from "./models";
import { realScheduler, type Scheduler } from "./toasts";

export const FRESH_POLL_MS = 2_000;
/** How long a root whose call failed is left alone. */
export const FRESH_RETRY_MS = 10_000;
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
// epoch moves when a watcher joins: the answer of a call sent before does not set the stamp.
type Item<S> = { stamp: string; epoch: number; misses: number; subs: Set<S> };
type Root = { files: Map<string, Item<FileSub>>; dirs: Map<string, Item<DirSub>>; retry?: () => void };
type Sent<S> = Map<string, { item: Item<S>; epoch: number }>;

// A trailing "~" says only that the stamp is young; the file is the same.
const bare = (stamp: string) => stamp.replace(/~$/, "");

// Moves the first n entries to the end.
function rotate<V>(map: Map<string, V>, n: number) {
  for (const [key, value] of [...map].slice(0, n)) {
    map.delete(key);
    map.set(key, value);
  }
}

// The next items of a call. Past the cap, they go to the end, so each gets its turn.
function take<S>(map: Map<string, Item<S>>, cap: number): [string, Item<S>][] {
  const picked = [...map].slice(0, cap);
  if (map.size > cap) rotate(map, cap);
  return picked;
}

export function createFileWatch({ fresh, scheduler, visibility }: { fresh: Fresh; scheduler: Scheduler; visibility: Visibility }) {
  const roots = new Map<string, Root>();
  // Roots whose call has not answered; kept apart from roots, so registering again does not ask twice.
  const inFlight = new Set<string>();
  let timer: (() => void) | undefined;
  let unwatchVisibility: (() => void) | undefined;

  const poll = (key: string) => {
    const root = roots.get(key);
    if (!root || root.retry || inFlight.has(key)) return;
    const files: Sent<FileSub> = new Map();
    const dirs: Sent<DirSub> = new Map();
    const req: FreshRequest = {
      files: take(root.files, FRESH_FILES).map(([path, item]) => {
        files.set(path, { item, epoch: item.epoch });
        const [first] = item.subs;
        return { path, version: first.held(), stamp: item.stamp };
      }),
      dirs: take(root.dirs, FRESH_DIRS).map(([path, item]) => {
        dirs.set(path, { item, epoch: item.epoch });
        return { path, stamp: item.stamp };
      }),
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
      const sent = files.get(change.path);
      // Unregistered meanwhile (or registered anew): the answer is dropped.
      if (!sent || roots.get(key)?.files.get(change.path) !== sent.item) continue;
      const item = sent.item;
      if (change.gone) {
        item.stamp = ""; // asked about until it is back
        // Many tools save by writing a new file and renaming it: one miss is not a deletion.
        if (++item.misses < 2) continue;
        for (const sub of [...item.subs]) {
          if (sub.toldGone) continue;
          sub.toldGone = true;
          sub.on("gone");
        }
        continue;
      }
      item.misses = 0;
      let allHold = true;
      for (const sub of [...item.subs]) {
        const held = sub.held();
        const back = sub.toldGone;
        sub.toldGone = false;
        const moved = held ? change.version !== held : sub.base !== undefined && bare(sub.base) !== bare(change.stamp);
        // A read that fails leaves held() where it was: the stamp is not kept, and the next tick says it again.
        if (held && change.version !== held) allHold = false;
        else sub.base = change.stamp;
        if (back || moved) sub.on("changed");
      }
      if (allHold && item.epoch === sent.epoch) item.stamp = change.stamp;
    }
    for (const change of res?.dirs ?? []) {
      const sent = dirs.get(change.path);
      if (!sent || roots.get(key)?.dirs.get(change.path) !== sent.item) continue;
      const item = sent.item;
      if (change.gone) {
        item.stamp = ""; // its parent's change removes the row
        continue;
      }
      if (item.epoch === sent.epoch) item.stamp = change.stamp;
      for (const sub of [...item.subs]) sub.onChanged();
    }
    // Out of time: the same order again would leave out the same last items.
    const root = roots.get(key);
    if (res?.truncated && root) {
      if (root.files.size <= FRESH_FILES) rotate(root.files, Math.ceil(files.size / 2));
      if (root.dirs.size <= FRESH_DIRS) rotate(root.dirs, Math.ceil(dirs.size / 2));
    }
  };

  // No toast: an older server has no such call, and a lost one says so itself.
  const failed = (key: string) => {
    const root = roots.get(key);
    if (!root || !visibility.visible()) return;
    // The wait only ends here: the next tick asks.
    root.retry = scheduler.after(FRESH_RETRY_MS, () => (root.retry = undefined));
  };

  const askAll = () => {
    for (const key of roots.keys()) poll(key);
  };

  const arm = () => {
    if (timer || !roots.size || !visibility.visible()) return;
    timer = scheduler.after(FRESH_POLL_MS, () => {
      timer = undefined;
      askAll();
      arm();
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
    askAll();
    arm();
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
      item.epoch++;
    } else {
      map.set(path, (item = { stamp: "", epoch: 0, misses: 0, subs: new Set() }));
    }
    item.subs.add(sub);
    if (first && visibility.visible()) {
      poll(key);
      arm();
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
