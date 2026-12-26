// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Workspace } from "../api";

// The Quality page: a folder's CI, Review and Tests, the three verification
// views that were tabs of Tasks, with the props Tasks gave them. The views
// themselves read the Go side; here they are stand-ins that say what they got.
const h = vi.hoisted(() => ({ ci: vi.fn(), review: vi.fn(), tests: vi.fn(), packages: vi.fn() }));
vi.mock("./Delivery", () => ({
  CIView: (p: unknown) => (h.ci(p), <p>ci view</p>),
  ReviewView: (p: unknown) => (h.review(p), <p>review view</p>),
}));
vi.mock("./Packages", () => ({ Packages: (p: unknown) => (h.packages(p), <p>delivery view</p>) }));
vi.mock("./TestsView", () => ({ TestsView: (p: unknown) => (h.tests(p), <p>tests view</p>) }));

import { Quality } from "./Quality";

const root = "remote://ab12cd34/srv/app";
const project: ProjectTasks = { project_id: "app", project_name: "app", root, available: true, in_progress: 0, blocked: 0, done: 0, tasks: [], server: "ab12cd34" };
const workspace: Workspace = { root, name: "app", project };

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("Quality", () => {
  it("has the CI, Review, Delivery and Tests tabs, in that order, and opens on CI", () => {
    const onSelect = vi.fn();
    render(<Quality workspace={workspace} selected="T1" onSelect={onSelect} />);
    expect(screen.getByRole("heading", { name: "Quality" })).toBeTruthy();
    const tabs = screen.getAllByRole("button").map((b) => b.textContent?.trim());
    expect(tabs).toEqual(["CI", "Review", "Delivery", "Tests"]);
    expect(screen.getByText("ci view")).toBeTruthy();
    expect(h.ci).toHaveBeenLastCalledWith({ project, selected: "T1", onSelect });
  });

  it("renders Review and Tests with the props the Tasks tabs gave them", () => {
    const onSelect = vi.fn();
    render(<Quality workspace={workspace} selected="" onSelect={onSelect} />);
    fireEvent.click(screen.getByRole("button", { name: "Review" }));
    expect(screen.getByText("review view")).toBeTruthy();
    expect(h.review).toHaveBeenLastCalledWith({ project });
    fireEvent.click(screen.getByRole("button", { name: "Delivery" }));
    expect(screen.getByText("delivery view")).toBeTruthy();
    expect(h.packages).toHaveBeenLastCalledWith({ project, onSelect });
    fireEvent.click(screen.getByRole("button", { name: "Tests" }));
    expect(screen.getByText("tests view")).toBeTruthy();
    expect(h.tests).toHaveBeenLastCalledWith({ project, onSelect });
  });

  it("with no orch project, renders none of the views", () => {
    render(<Quality workspace={{ root, name: "app", project: null }} selected="" onSelect={() => {}} />);
    expect(screen.queryByText("ci view")).toBeNull();
    expect(h.ci).not.toHaveBeenCalled();
  });
});
