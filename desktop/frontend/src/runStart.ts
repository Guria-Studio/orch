import { Projects } from "../bindings/github.com/Guria-Studio/orch/desktop";
import type { RunOptions } from "./nextRun";

// The bound call a run starts by. A host too old for the options refuses them
// (run.options_unsupported): it never starts a full run instead.
export function startRun(root: string, options: RunOptions) {
  return Projects.StartRun(root, options);
}
