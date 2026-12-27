import { projectBase, type ProjectRef } from "./api";
import { t } from "./i18n";

// A task's endpoints on the dashboard API, served in-process under
// /p/<project>/ (internal/dashboard): the task page, its activity and the
// right panel's Changes all read and write through these.

export const taskBase = (project: ProjectRef, taskId: string) => `${projectBase(project)}/api/task/${encodeURIComponent(taskId)}`;

// A write the dashboard takes from its local operator; a refusal throws the
// server's detail.
export async function postJSON<T>(url: string, body: unknown, method = "POST"): Promise<T> {
  const res = await fetch(url, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  const text = await res.text();
  let data: unknown = text;
  try {
    data = JSON.parse(text);
  } catch {
    // not JSON: the text is the message
  }
  // The status too: an orch without the route says so only there.
  if (!res.ok) throw Object.assign(new Error((data as { detail?: string })?.detail || text || t("tasks.page.request_failed", { status: res.status })), { status: res.status });
  return data as T;
}

// The server's message on a write, or ours when it sent none.
export const replyMessage = (r: unknown, fallback: string) => (r as { message?: string })?.message || fallback;
export const errorText = (err: unknown) => String((err as Error)?.message ?? err);
