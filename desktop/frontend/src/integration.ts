import { errorText } from "./coded";

// What the local work branch holds: GET /api/integration
// (internal/dashboard/integrationroutes.go). Pure but for the fetch it is given.

export type Integration = {
  base: string;
  pr_base: string;
  ahead: number;
  files: string[];
  tasks: { id: string; title: string }[];
  push_cmd: string;
  pr_cmd: string;
  checked_out_dirty: boolean;
};

export type Work = { kind: "work" | "empty"; data: Integration } | { kind: "absent" } | { kind: "error"; error: string };

export async function readIntegration(base: string, read: (url: string) => Promise<Response>): Promise<Work> {
  try {
    const res = await read(`${base}/api/integration`);
    const text = await res.text();
    // A forge project answers 404, and so does an orch from before the view.
    if (res.status === 404) return { kind: "absent" };
    if (!res.ok) {
      let detail = text;
      try {
        detail = (JSON.parse(text) as { detail?: string }).detail || text;
      } catch {
        // not JSON: the text is the message
      }
      return { kind: "error", error: detail || String(res.status) };
    }
    const data = JSON.parse(text) as Integration;
    return { kind: data.ahead > 0 ? "work" : "empty", data };
  } catch (err) {
    return { kind: "error", error: errorText(err) };
  }
}
