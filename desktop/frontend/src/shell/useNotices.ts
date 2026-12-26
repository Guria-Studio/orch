import { useEffect, useRef } from "react";
import { Events } from "@wailsio/runtime";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { OpenTarget } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { projectBase, type ProjectRef } from "../api";
import { useLanguage } from "../i18n";

// The page's half of the system notices (desktop/notices.go): it says which
// language they speak, and a click on one opens its task, or its project when
// it names none. A project that is not in the window opens nothing.
export function useNotices(
  projects: readonly ProjectRef[],
  onOpenTask: (projectBase: string, taskId: string) => void,
  onOpenProject: (projectBase: string) => void,
) {
  const lang = useLanguage();
  // Untold, they speak the saved language, or English.
  useEffect(() => void Projects.SetNoticeLanguage(lang).catch(() => {}), [lang]);

  const open = useRef((_: OpenTarget) => {});
  open.current = ({ server, project, task }) => {
    const base = projectBase({ project_id: project, server });
    if (!projects.some((p) => projectBase(p) === base)) return;
    if (task) onOpenTask(base, task);
    else onOpenProject(base);
  };
  useEffect(() => Events.On("open-target", (e) => open.current(e.data)), []);
}
