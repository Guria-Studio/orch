// @vitest-environment jsdom
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import type { TransferConflict } from "../../fileTransfer";
import { askConflicts } from "./ConflictDialog";

afterEach(cleanup);

const clash = (name: string, over: Partial<TransferConflict> = {}): TransferConflict => ({ item: name, existing: `docs/${name}`, itemDir: false, existingDir: false, ...over });
const three = [clash("a.txt"), clash("b.txt"), clash("c.txt")];

describe("askConflicts", () => {
  it("answers one conflict Keep both", async () => {
    const p = askConflicts([clash("a.txt")], false);
    fireEvent.click(await screen.findByRole("button", { name: "Keep both" }));
    expect(await p).toEqual({ "a.txt": "keep_both" });
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("does not offer Replace on a server folder", async () => {
    const p = askConflicts([clash("a.txt")], true);
    await screen.findByRole("alertdialog");
    expect(screen.queryByRole("button", { name: "Replace" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Skip" }));
    await p;
  });

  it("offers Replace on a local folder", async () => {
    const p = askConflicts([clash("a.txt")], false);
    fireEvent.click(await screen.findByRole("button", { name: "Replace" }));
    expect(await p).toEqual({ "a.txt": "replace" });
  });

  it("answers the rest the same way with Apply to all", async () => {
    const p = askConflicts(three, false);
    fireEvent.click(await screen.findByRole("checkbox", { name: "Apply to all" }));
    fireEvent.click(screen.getByRole("button", { name: "Skip" }));
    expect(await p).toEqual({ "a.txt": "skip", "b.txt": "skip", "c.txt": "skip" });
  });

  it("asks one at a time and hides Apply to all on the last", async () => {
    const p = askConflicts(three, false);
    fireEvent.click(await screen.findByRole("button", { name: "Keep both" }));
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(screen.queryByRole("checkbox")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Skip" }));
    expect(await p).toEqual({ "a.txt": "keep_both", "b.txt": "replace", "c.txt": "skip" });
  });

  it("Escape on the second keeps the first and skips the rest", async () => {
    const p = askConflicts(three, false);
    fireEvent.click(await screen.findByRole("button", { name: "Keep both" }));
    fireEvent.keyDown(screen.getByRole("alertdialog"), { key: "Escape" });
    expect(await p).toEqual({ "a.txt": "keep_both", "b.txt": "skip", "c.txt": "skip" });
  });

  it("focuses Keep both when it opens and gives the focus back", async () => {
    const opener = document.createElement("button");
    document.body.appendChild(opener);
    opener.focus();
    const p = askConflicts([clash("a.txt")], false);
    const keep = await screen.findByRole("button", { name: "Keep both" });
    expect(document.activeElement).toBe(keep);
    fireEvent.click(keep);
    await p;
    expect(document.activeElement).toBe(opener);
    opener.remove();
  });

  it("names both items and whether each is a folder", async () => {
    const p = askConflicts([clash("a", { existing: "docs/a", itemDir: true })], false);
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog.getAttribute("aria-labelledby")).toContain(" ");
    const name = dialog.getAttribute("aria-labelledby")!.split(" ").map((id) => document.getElementById(id)?.textContent).join(" ");
    expect(name).toContain("“a” already exists");
    expect(name).toContain("a/");
    expect(screen.getByText("Already there: docs/a")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Skip" }));
    await p;
  });

  it("wraps Tab from the last control to the first", async () => {
    const p = askConflicts([clash("a.txt")], false);
    const skip = await screen.findByRole("button", { name: "Skip" });
    skip.focus();
    fireEvent.keyDown(skip, { key: "Tab" });
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Keep both" }));
    fireEvent.click(skip);
    await p;
  });
});
