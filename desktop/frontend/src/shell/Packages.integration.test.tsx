// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import { Packages } from "./Packages";

// The work branch is part of Quality > Delivery.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const project = { project_id: "app", tasks: [] } as unknown as ProjectTasks;
const work = { base: "orch/work", pr_base: "main", ahead: 0, files: [], tasks: [], push_cmd: "", pr_cmd: "", checked_out_dirty: false };

it("shows the work branch beside what each package delivered", async () => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => new Response(JSON.stringify(url.endsWith("/api/integration") ? work : []), { status: 200 })));
  render(<Packages project={project} onSelect={() => {}} />);
  expect(await screen.findByRole("region", { name: "Work branch orch/work against main" })).toBeTruthy();
});
