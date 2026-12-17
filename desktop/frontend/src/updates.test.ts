import { describe, expect, it } from "vitest";
import { updateNotice } from "./updates";

const newer = { current: "v0.30.0", latest: "v0.31.0", url: "https://github.com/Guria-Studio/orch/releases/tag/v0.31.0" };

describe("updateNotice", () => {
  it("shows a newer app with its release page", () => {
    expect(updateNotice(newer, null)).toEqual({ latest: "v0.31.0", url: newer.url });
  });

  it("shows nothing when up to date, off, or not answered", () => {
    expect(updateNotice({ current: "v0.31.0" }, null)).toBeNull();
    expect(updateNotice({ current: "dev", off: "dev" }, null)).toBeNull();
    expect(updateNotice({ ...newer, off: "setting" }, null)).toBeNull();
    expect(updateNotice(null, null)).toBeNull();
  });

  it("stays hidden for a dismissed version, and comes back for the next one", () => {
    expect(updateNotice(newer, "v0.31.0")).toBeNull();
    expect(updateNotice({ ...newer, latest: "v0.32.0" }, "v0.31.0")).not.toBeNull();
  });

  it("never opens a page outside github.com", () => {
    expect(updateNotice({ ...newer, url: "https://evil.example/orch.dmg" }, null)).toBeNull();
    expect(updateNotice({ ...newer, url: "http://github.com/x" }, null)).toBeNull();
  });
});
