// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { ScmStatus } from "../scm";

const git = vi.hoisted(() => ({ PrepareDiscard: vi.fn(), Discard: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Git: git }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));

import { SourceControl } from "./SourceControl";

afterEach(cleanup);

const file = { path: "new.txt", status: "untracked" };
const status = { isRepo: true, branch: "main", staged: [], changes: [], untracked: [file], conflicted: [] } as unknown as ScmStatus;
const panel = (root: string, server?: string) => <SourceControl root={root} server={server} status={status} error="" refresh={async () => {}} onOpenDiff={() => {}} onOpenFile={() => {}} />;

// #818: an untracked file on a server goes to that server's trash, so the
// question must not leave the person looking for it in this Mac's.
it.each([
  ["remote://s1/srv/app", "alpha", true],
  ["/Users/me/app", undefined, false],
])("asks before discarding an untracked file of %s", async (root, server, named) => {
  git.PrepareDiscard.mockResolvedValue({ root, path: "new.txt", status: "untracked", summary: "", summaryCode: "git.discard.untracked_to_trash", added: 1, deleted: 0, token: "t", expiresAt: "" });
  render(panel(root, server));
  fireEvent.click(await screen.findByRole("button", { name: /Discard.*new\.txt/ }));

  expect(await screen.findByText(/This untracked file will be moved to the Trash/)).toBeTruthy();
  expect(!!screen.queryByText(/It goes to the trash of alpha, not to the trash of this Mac/)).toBe(named);
});
