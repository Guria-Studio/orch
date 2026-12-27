// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectRef } from "../api";
import { copyOrSay } from "../clipboard";
import type { Integration } from "../integration";
import { setLanguage } from "../i18n";
import { IntegrationSection } from "./Integration";

vi.mock("../clipboard", () => ({ copyOrSay: vi.fn() }));

afterEach(() => {
  cleanup();
  setLanguage("en");
  vi.unstubAllGlobals();
});

const project = { project_id: "app" } as ProjectRef;
const data: Integration = {
  base: "orch/work",
  pr_base: "main",
  ahead: 2,
  files: ["a.txt", "b.txt"],
  tasks: [{ id: "T1", title: "Sign in" }],
  push_cmd: "git push -u origin 'orch/work'",
  pr_cmd: "gh pr create --head 'orch/work' --base 'main'",
  checked_out_dirty: false,
};
const serve = (status: number, body: unknown) => {
  const read = vi.fn(async () => new Response(JSON.stringify(body), { status }));
  vi.stubGlobal("fetch", read);
  return read;
};

describe("the work branch in Delivery", () => {
  it("shows what joined, and copies the commands", async () => {
    serve(200, data);
    render(<IntegrationSection project={project} />);
    const region = await screen.findByRole("region", { name: "Work branch orch/work against main" });
    for (const words of ["2 commits", "2 files", "a.txt", "T1", "Sign in", data.push_cmd, data.pr_cmd]) expect(region.textContent).toContain(words);
    expect(screen.queryByRole("alert")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Copy the PR command" }));
    expect(copyOrSay).toHaveBeenLastCalledWith(data.pr_cmd);
    fireEvent.click(screen.getByRole("button", { name: "Copy" }));
    expect(copyOrSay).toHaveBeenLastCalledWith(data.push_cmd);
  });

  it("warns that the branch is checked out with changes", async () => {
    serve(200, { ...data, checked_out_dirty: true, push_cmd: "", pr_cmd: "" });
    render(<IntegrationSection project={project} />);
    expect((await screen.findByRole("alert")).textContent).toContain("uncommitted changes");
    expect(screen.queryByRole("button")).toBeNull(); // no remote, nothing to copy
  });

  it("says nothing joined, and a failed read", async () => {
    serve(200, { ...data, ahead: 0, files: [], tasks: [] });
    render(<IntegrationSection project={project} />);
    await screen.findByText("Nothing joined yet");
    cleanup();
    setLanguage("es");
    serve(500, { detail: "no git" });
    render(<IntegrationSection project={project} />);
    await screen.findByText("No se pudo leer la rama: no git");
  });

  it("is absent for a forge project", async () => {
    const read = serve(404, { detail: "the project does not merge into a local branch" });
    const { container } = render(<IntegrationSection project={project} />);
    await vi.waitFor(() => expect(read).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 0));
    expect(container.innerHTML).toBe("");
  });
});
