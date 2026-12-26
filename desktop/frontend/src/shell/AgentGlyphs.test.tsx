// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import type { AgentGlyph } from "../sidebarModel";
import { AgentGlyphs } from "./AgentGlyphs";

afterEach(cleanup);

const task = (over: Partial<AgentGlyph> = {}): AgentGlyph => ({
  key: "task:T7",
  kind: "task",
  brand: "claude",
  label: "Seven",
  working: true,
  attention: null,
  taskId: "T7",
  ...over,
});

describe("AgentGlyphs task glyphs", () => {
  it("a working glyph has the spinner, no ! and says who works on what", () => {
    const { container } = render(<AgentGlyphs agents={[task()]} />);
    expect(screen.getByRole("img", { name: "Claude working on T7" })).toBeTruthy();
    expect(container.querySelector("[data-ring]")).not.toBeNull();
    expect(container.querySelector("[data-attention]")).toBeNull();
  });

  it("a question glyph has the ! and no spinner", () => {
    const { container } = render(<AgentGlyphs agents={[task({ working: false, attention: "question" })]} />);
    expect(screen.getByRole("img", { name: "Claude waiting: question on T7" })).toBeTruthy();
    expect(container.querySelector("[data-ring]")).toBeNull();
    expect(container.querySelector("[data-attention='question']")?.textContent).toBe("!");
  });

  it("a looping glyph is named looping and marked", () => {
    const { container } = render(<AgentGlyphs agents={[task({ attention: "looping" })]} />);
    expect(screen.getByRole("img", { name: "Claude looping on T7" })).toBeTruthy();
    expect(container.querySelector("[data-attention='looping']")?.textContent).toBe("!");
  });

  it("a stalled glyph is named stalled", () => {
    render(<AgentGlyphs agents={[task({ attention: "stalled" })]} />);
    expect(screen.getByRole("img", { name: "Claude stalled on T7" })).toBeTruthy();
  });
});
