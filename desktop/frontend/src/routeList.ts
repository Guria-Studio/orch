import { t } from "./i18n";

// What GET <project>/api/router answers, as far as the project's settings
// read it. task_size and skills_off come for small routes only, and not at all
// from an older orch, which runs every route as normal.
export type Route = { key: string; backend: string; cli_model: string; task_size?: "small"; skills_off?: "all" | "partial" | "none" };
export type RouterAnswer = { path: string; routes: Route[]; error?: string };

// A row's size, and the line about the skills a small route leaves on ("" when
// there is nothing to say).
export function routeText(r: Route): { size: string; skills: string } {
  if (r.task_size !== "small") return { size: t("shell.routes.normal"), skills: "" };
  const key = r.skills_off === "none" ? "shell.routes.skills_on" : r.skills_off === "partial" ? "shell.routes.skills_partial" : null;
  return { size: t("shell.routes.small"), skills: key ? t(key, { backend: r.backend }) : "" };
}
