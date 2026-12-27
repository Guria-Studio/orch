import { useEffect } from "react";
import { projectBase, type ProjectTasks } from "../../api";
import { reloadPermissions, usePermissions } from "../../claudePerms";
import "../../i18n/perms";
import { Approved, PendingAcp } from "./Approved";

/** The approved permissions in the project's settings; nothing with none, or with an orch that lists none. */
export default function ApprovedSettings({ project }: { project: ProjectTasks }) {
  const base = projectBase(project);
  const perms = usePermissions(base, "");
  useEffect(() => void reloadPermissions(base), [base]);
  return perms ? (
    <>
      <PendingAcp root={project.root} base={base} perms={perms} />
      <Approved root={project.root} base={base} perms={perms} />
    </>
  ) : null;
}
