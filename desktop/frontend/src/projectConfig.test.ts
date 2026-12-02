import { describe, expect, it } from "vitest";
import { changedValues, configValues, editedSections, type Effective } from "./projectConfig";

const data: Effective = {
  path: "/p/.orchestrator/config.yaml",
  sections: [
    { name: "retry", entries: [{ key: "retry.max_attempts", value: "3" }, { key: "retry.backoff_seconds", value: "30" }] },
    { name: "notifications", entries: [{ key: "notifications.slack_webhook", value: "(set)" }] },
    { name: "dispatch", entries: [{ key: "dispatch.tdd", value: "false" }] },
  ],
  sources: null,
  warnings: null,
};

describe("editedSections", () => {
  it("keeps the edited keys the config has, and drops a section left empty", () => {
    const got = editedSections(configValues(data)).map((s) => `${s.id}:${s.keys.join(",")}`);
    expect(got).toEqual(["ejecucion:dispatch.tdd", "reintentos:retry.max_attempts,retry.backoff_seconds", "notificaciones:notifications.slack_webhook"]);
  });
});

describe("changedValues", () => {
  it("sends only what differs from the file, never an untouched credential", () => {
    const values = configValues(data);
    expect(changedValues({ "retry.max_attempts": "3", "retry.backoff_seconds": "60", "dispatch.tdd": "true" }, values)).toEqual({ "retry.backoff_seconds": "60", "dispatch.tdd": "true" });
    expect(changedValues({}, values)).toEqual({});
    // its field starts empty, so emptying it again changes nothing
    expect(changedValues({ "notifications.slack_webhook": "" }, values)).toEqual({});
    expect(changedValues({ "notifications.slack_webhook": "https://hooks.example/x" }, values)).toEqual({ "notifications.slack_webhook": "https://hooks.example/x" });
  });
});
