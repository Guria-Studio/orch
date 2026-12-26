import { beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ StartRun: vi.fn() }));
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h }));

import "./i18n/runfeed";
import { startRun } from "./runStart";

beforeEach(() => void h.StartRun.mockReset().mockResolvedValue({ running: true }));

describe("startRun", () => {
  it("with no options starts the run", async () => {
    await startRun("/srv/app", { small: false, stop_after_s: 0 });
    expect(h.StartRun).toHaveBeenCalledWith("/srv/app");
  });

  // Until the seam carries them (F31.2.T4): never a full run instead.
  it.each([{ small: true, stop_after_s: 0 }, { small: false, stop_after_s: 3600 }])("with %o starts nothing", async (options) => {
    await expect(startRun("/srv/app", options)).rejects.toThrow("nothing was started");
    expect(h.StartRun).not.toHaveBeenCalled();
  });
});
