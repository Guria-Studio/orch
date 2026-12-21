// @vitest-environment jsdom
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { CLIUsage } from "../models";

vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: { CLIUsage: vi.fn(), UsageSpend: vi.fn() } }));

import { createUsageStore } from "../usageStore";
import { Usage } from "./Usage";

const cli = (id: string, utilization: number): CLIUsage =>
  ({ id, name: id, via: "", detected: true, off: false, asOf: "", note: "", windows: [{ window: "five_hour", utilization, resets_at: 0 }] }) as unknown as CLIUsage;

// A store on fixed loaders: no Go side, no timers that matter here.
const fake = () => createUsageStore({ cliUsage: async () => [cli("claude", 0.4), cli("codex", 0.82)], usageSpend: async () => [], quota: async () => [] });

beforeEach(() => {
  localStorage.setItem("orch.usage.collapsed", "1");
  Element.prototype.scrollIntoView = vi.fn();
});

afterEach(() => {
  cleanup();
  localStorage.clear();
});

describe("Usage, asked to reveal a CLI", () => {
  it("unfolds a folded panel, focuses that CLI's row and clears the request", async () => {
    const store = fake();
    render(<Usage store={store} />);
    await screen.findByRole("button", { name: /^Usage: codex/ });
    store.reveal("codex");
    await waitFor(() => expect(document.activeElement?.id).toBe("usage-card-codex"));
    expect(screen.getByRole("button", { name: "Usage" }).getAttribute("aria-expanded")).toBe("true");
    expect(store.pendingReveal()).toBeNull();
    expect(Element.prototype.scrollIntoView).toHaveBeenCalled();
  });

  it("does the same for a request made before the panel was mounted", async () => {
    const store = fake();
    store.reveal("codex");
    render(<Usage store={store} />);
    await waitFor(() => expect(document.activeElement?.id).toBe("usage-card-codex"));
    expect(screen.getByRole("button", { name: "Usage" }).getAttribute("aria-expanded")).toBe("true");
    expect(store.pendingReveal()).toBeNull();
  });

  it("drops a request for a CLI that is not listed", async () => {
    const store = fake();
    store.reveal("nope");
    render(<Usage store={store} />);
    await waitFor(() => expect(store.pendingReveal()).toBeNull());
  });
});
