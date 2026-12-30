import { useCallback, useEffect, useState } from "react";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { About } from "../models";
import { useLatest, useOnReturn } from "../reread";

/** What Settings says about this copy of the app (Projects.About); null while it loads. */
export function useAbout() {
  const [about, setAbout] = useState<About | null>(null);
  const latest = useLatest();
  const reload = useCallback(() => {
    const take = latest.ask();
    void Projects.About().then((a) => take() && setAbout(a), () => {});
  }, [latest]);
  useEffect(reload, [reload]);
  useOnReturn(reload);
  return { about, reload };
}
