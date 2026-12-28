// @vitest-environment jsdom
import { cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Git: { Status: () => Promise.resolve({ isRepo: true, head: "abc" }) } }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));

import { useGitStatus } from "./gitStatus";
import { GIT_STATUS_EVENT } from "./scm";

afterEach(cleanup);

describe("useGitStatus", () => {
  it("tells each status it reads, for the open diffs", async () => {
    const heard = vi.fn();
    window.addEventListener(GIT_STATUS_EVENT, (e) => heard((e as CustomEvent).detail));
    renderHook(() => useGitStatus("/r", false));
    await waitFor(() => expect(heard).toHaveBeenCalledWith({ root: "/r", status: expect.objectContaining({ head: "abc", staged: [] }) }));
  });
});
