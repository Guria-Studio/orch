// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { ProjectRef, Task } from "../api";
import { TaskActivity } from "./TaskActivity";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// Five edits of one file read as one repeated call: on record, no alert.
it("does not call a repeated edit a stuck agent", async () => {
  const loop = (ts: string, extra: Record<string, unknown>) => ({ ts, task_id: "T-1", event_type: "agent_looping", backend: "claude", raw: { extra } });
  const events = [loop("2026-12-22T15:41:00Z", { vague: true }), loop("2026-12-22T15:42:00Z", {})];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(url.includes("/api/events") ? { events } : { offset: 0, exists: false, steps: [] })));
  render(<TaskActivity project={{ project_id: "p" } as ProjectRef} task={{ id: "T-1", status: "done", comments: [], last_updated: "" } as unknown as Task} />);
  const dot = (text: string) => screen.getByText(text).closest("li")?.querySelector("span > span")?.className;
  await screen.findByText("notes that the agent repeats a call; it may be ordinary work");
  expect(dot("notes that the agent repeats a call; it may be ordinary work")).toContain("bg-sky-500");
  expect(dot("says the agent looks stuck: it repeats the same call")).toContain("bg-yellow-500");
});
