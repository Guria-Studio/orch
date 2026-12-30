// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "../../i18n";
import type { CanvasApi } from "./canvasApi";
import { CanvasControls } from "./CanvasControls";

const api = { view: () => ({ x: 0, y: 0, z: 1 }), onSettle: () => () => {}, bounds: () => ({ min: 0.1, max: 2 }), wheel: "always", viewport: { current: null } } as unknown as CanvasApi;

afterEach(() => {
  cleanup();
  setLanguage("en");
});

describe("CanvasControls", () => {
  it.each([
    ["en", "Fit to view", "Fit"],
    ["es", "Ajustar a la vista", "Ajustar"],
    ["pt", "Ajustar à vista", "Ajustar"],
  ])("writes the fit button in %s", (lang, name, text) => {
    setLanguage(lang as "es");
    render(<CanvasControls api={api} />);
    expect(screen.getByRole("button", { name }).textContent).toBe(text);
  });
});
