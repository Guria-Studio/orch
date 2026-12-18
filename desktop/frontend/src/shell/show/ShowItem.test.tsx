// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// A body that throws stands in for a broken component; the others render
// their component's name.
vi.mock("./bodies", () => ({
  default: ({ shown }: { shown: { component: string; data: { boom?: boolean } } }) => {
    if (shown.data.boom) throw new Error("body broke");
    return <p>body of {shown.component}</p>;
  },
}));

const { ShowItem } = await import("./ShowItem");

function swallow(event: ErrorEvent) {
  event.preventDefault();
}
beforeEach(() => {
  window.addEventListener("error", swallow);
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.spyOn(console, "warn").mockImplementation(() => {});
});
afterEach(() => {
  cleanup();
  window.removeEventListener("error", swallow);
  vi.restoreAllMocks();
});

const item = (shown: object) => ({ kind: "show" as const, id: "s1", shown: { id: "s1", v: 1, at: "2026-12-17T10:05:00Z", source: "orch" as const, data: {}, component: "tasks", ...shown } });

describe("ShowItem", () => {
  it("draws a known component under its heading and its as-of stamp", async () => {
    render(<ShowItem item={item({})} />);
    expect(screen.getByRole("heading", { name: "Tasks" })).toBeTruthy();
    expect(screen.getByText(/^as of /)).toBeTruthy();
    expect(await screen.findByText("body of tasks")).toBeTruthy();
  });

  it("draws an unknown component as its text inside the fallback frame", () => {
    render(<ShowItem item={item({ component: "gantt", data: { bars: ["<img src=x onerror=alert(1)>"] } })} />);
    expect(screen.getByText("Cannot show this component")).toBeTruthy();
    expect(document.querySelector("pre")?.textContent).toContain("<img src=x onerror=alert(1)>");
    expect(document.querySelector("img")).toBeNull();
  });

  it("falls back to the text when a body throws, and the rest of the thread renders", async () => {
    render(
      <>
        <ShowItem item={item({ data: { boom: true } })} />
        <p>the next message</p>
      </>,
    );
    expect(await screen.findByText("Cannot show this component")).toBeTruthy();
    expect(screen.getByText("the next message")).toBeTruthy();
  });

  it("marks a component whose data came from the agent", () => {
    render(<ShowItem item={item({ component: "options", source: "agent" })} />);
    expect(screen.getByText("Data from the agent")).toBeTruthy();
  });

  it("marks an agent chart with the word and an icon, above its body (FR-20)", async () => {
    render(<ShowItem item={item({ component: "chart", source: "agent", data: { kind: "bar", labels: [], series: [] } })} />);
    const mark = screen.getByText("Data from the agent");
    expect(mark.closest("[role=note]")?.querySelector("svg")).toBeTruthy();
    const body = await screen.findByText("body of chart");
    expect(mark.compareDocumentPosition(body) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("does not mark orch's own figures", () => {
    render(<ShowItem item={item({ component: "spend", source: "orch" })} />);
    expect(screen.queryByText("Data from the agent")).toBeNull();
  });

  it("an agent chart's title is its heading, as text (NFR-1)", () => {
    render(<ShowItem item={item({ component: "chart", source: "agent", data: { kind: "bar", title: "<img src=x onerror=alert(1)>", labels: [], series: [] } })} />);
    expect(screen.getByRole("heading", { name: "<img src=x onerror=alert(1)>" })).toBeTruthy();
    expect(document.querySelector("img")).toBeNull();
  });

  it("a table without a title takes the default heading", () => {
    render(<ShowItem item={item({ component: "table", source: "agent", data: { columns: ["a"], rows: [] } })} />);
    expect(screen.getByRole("heading", { name: "Table" })).toBeTruthy();
  });
});
