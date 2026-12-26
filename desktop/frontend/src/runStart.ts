import { Projects } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { t } from "./i18n";
import type { RunOptions } from "./nextRun";

// The bound call a run starts by. It takes no options until the seam carries
// them (F31.2.T4: StartRun(root, options)), and until then a run asked with
// some is refused: a full run is never started instead. Joining it is one line,
// `return Projects.StartRun(root, options)`, and the refusal goes.
export function startRun(root: string, options: RunOptions) {
  if (options.small || options.stop_after_s) return Promise.reject(new Error(t("runfeed.pre.unsupported")));
  return Projects.StartRun(root);
}
