import { describe, expect, it, vi } from "vitest";
import { readIntegration, type Integration } from "./integration";

const data: Integration = { base: "orch/work", pr_base: "main", ahead: 2, files: ["a.txt"], tasks: [{ id: "T1", title: "Sign in" }], push_cmd: "", pr_cmd: "", checked_out_dirty: false };
const answer = (status: number, body: unknown) => vi.fn(async (_url: string) => new Response(typeof body === "string" ? body : JSON.stringify(body), { status }));

describe("readIntegration", () => {
  it("answers what the work branch holds, from the project's own address", async () => {
    const read = answer(200, data);
    expect(await readIntegration("/r/s/p/app", read)).toEqual({ kind: "work", data });
    expect(read).toHaveBeenCalledWith("/r/s/p/app/api/integration");
  });

  it("says nothing joined", async () => {
    const none = { ...data, ahead: 0, files: [], tasks: [] };
    expect(await readIntegration("/p/app", answer(200, none))).toEqual({ kind: "empty", data: none });
  });

  // A forge project answers 404, and so does an orch from before the view.
  it("is absent on 404", async () => {
    expect(await readIntegration("/p/app", answer(404, { detail: "the project does not merge into a local branch" }))).toEqual({ kind: "absent" });
    expect(await readIntegration("/p/app", answer(404, "404 page not found"))).toEqual({ kind: "absent" });
  });

  it("says why a read failed", async () => {
    expect(await readIntegration("/p/app", answer(500, { detail: "no git" }))).toEqual({ kind: "error", error: "no git" });
    expect(await readIntegration("/p/app", answer(502, "bad gateway"))).toEqual({ kind: "error", error: "bad gateway" });
    expect(await readIntegration("/p/app", vi.fn(async () => Promise.reject(new Error("offline"))))).toEqual({ kind: "error", error: "offline" });
  });
});
