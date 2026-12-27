// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ServerInfo } from "../servers";

// The tasks view of a folder on a server whose portfolio the window has not
// read (the server offline, or not answered yet) says where its tasks come
// from, instead of an empty reason.
vi.mock("./RunPanel", () => ({ RunPanel: () => null }));
vi.mock("./Delivery", () => ({ CIView: () => null, ReviewView: () => null }));
vi.mock("./TestsView", () => ({ TestsView: () => null }));

import { Tasks } from "./Tasks";

afterEach(cleanup);

const devbox: ServerInfo = { id: "ab12cd34", name: "devbox", target: "me@devbox", state: "offline", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" };

describe("Tasks of a server folder", () => {
  it("says the tasks come from the server once it has read the folder", () => {
    render(<Tasks workspace={{ root: "remote://ab12cd34/srv/app", name: "app", project: null }} servers={[devbox]} selected="" onSelect={() => {}} onInit={() => {}} />);
    expect(screen.getByText("app is on devbox: its tasks show here once devbox is connected and has read the folder.")).toBeTruthy();
  });

  it("keeps a local folder's reason as it was", () => {
    render(<Tasks workspace={{ root: "/Users/me/app", name: "app", project: null, reason: "config load failed" }} servers={[devbox]} selected="" onSelect={() => {}} onInit={() => {}} />);
    expect(screen.getByText("config load failed")).toBeTruthy();
    expect(screen.queryByText(/is on devbox/)).toBeNull();
  });
});

describe("Tasks with the server gone", () => {
  it("says the server is offline, not that the folder has no tasks, and translates what the server said", () => {
    render(<Tasks workspace={{ root: "remote://ab12cd34/srv/app", name: "app", project: null, reason: "offline" }} servers={[devbox]} selected="" onSelect={() => {}} onInit={() => {}} />);
    expect(screen.getByText("devbox is offline")).toBeTruthy();
    expect(screen.queryByText("app has no orch tasks")).toBeNull();
    expect(screen.queryByText("offline")).toBeNull();
    expect(screen.getByText(/app is on devbox/)).toBeTruthy();
  });
});
