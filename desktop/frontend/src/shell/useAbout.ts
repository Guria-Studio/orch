import { useCallback, useEffect, useState } from "react";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { About } from "../models";

/** What Settings says about this copy of the app (Projects.About); null while it loads. */
export function useAbout() {
  const [about, setAbout] = useState<About | null>(null);
  const reload = useCallback(() => void Projects.About().then(setAbout, () => {}), []);
  useEffect(reload, [reload]);
  return { about, reload };
}
