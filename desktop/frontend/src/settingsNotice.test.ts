import { describe, expect, it, vi } from "vitest";
import { reportSettingsNotice } from "./settingsNotice";

const moved = { path: "/cfg/desktop.json", movedTo: "/cfg/desktop.json.broken-20260304T050607Z", error: "reading: bad" };
const stuck = { path: "/cfg/desktop.json", movedTo: "", error: "reading: bad; moving: denied" };

describe("reportSettingsNotice", () => {
  it("pushes one error toast naming where a moved file is", async () => {
    const push = vi.fn();
    await reportSettingsNotice(async () => moved, push);
    expect(push).toHaveBeenCalledTimes(1);
    expect(push).toHaveBeenCalledWith({
      kind: "error",
      text: `orch could not read its settings and started with empty ones. Your file was not deleted: it is at ${moved.movedTo}`,
      detail: moved.error,
    });
  });

  it("says no change is saved when the file could not be moved", async () => {
    const push = vi.fn();
    await reportSettingsNotice(async () => stuck, push);
    expect(push).toHaveBeenCalledTimes(1);
    expect(push).toHaveBeenCalledWith({
      kind: "error",
      text: `orch could not read its settings at ${stuck.path}. Fix that file and restart orch: no change is saved until then`,
      detail: stuck.error,
    });
  });

  it.each([
    ["an empty notice", async () => ({ path: "", movedTo: "", error: "" })],
    ["null", async () => null],
    ["a rejected call", () => Promise.reject(new Error("no bridge"))],
  ])("pushes nothing for %s", async (_name, read) => {
    const push = vi.fn();
    await reportSettingsNotice(read, push);
    expect(push).not.toHaveBeenCalled();
  });
});
