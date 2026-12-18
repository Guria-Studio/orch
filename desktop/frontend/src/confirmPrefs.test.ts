import { beforeEach, describe, expect, it } from "vitest";
import { applyConfirmPrefs, asks } from "./confirmPrefs";

describe("confirmPrefs", () => {
  beforeEach(() => applyConfirmPrefs({}));

  it("asks by default, as the app always did", () => {
    expect(asks("codeRun")).toBe(true);
    expect(asks("worktreeWrite")).toBe(true);
    applyConfirmPrefs(undefined);
    expect(asks("codeRun")).toBe(true);
  });

  it("follows the saved prefs, each on its own", () => {
    applyConfirmPrefs({ confirmCodeRunOff: true });
    expect(asks("codeRun")).toBe(false);
    expect(asks("worktreeWrite")).toBe(true);
    applyConfirmPrefs({ confirmWorktreeWriteOff: true });
    expect(asks("codeRun")).toBe(true);
    expect(asks("worktreeWrite")).toBe(false);
  });
});
