import { describe, expect, it } from "vitest";
import { changedValues, configValues, editedSections, fieldKind, type Effective } from "./projectConfig";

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

describe("fieldKind", () => {
  it("picks the control from the key, and from the value for true/false", () => {
    expect(fieldKind("dispatch.tdd", "false")).toEqual({ kind: "bool" });
    expect(fieldKind("retry.max_attempts", "3")).toEqual({ kind: "number", step: 1 });
    expect(fieldKind("budget.per_dispatch_usd", "0.5")).toEqual({ kind: "number", step: 0.01 });
    expect(fieldKind("dashboard.language", "es")).toEqual({ kind: "select", options: ["en", "es", "pt"] });
    expect(fieldKind("dispatch.base_branch", "main")).toEqual({ kind: "text" });
  });

  it("keeps a value the list does not know, such as a preset of the project's own", () => {
    expect(fieldKind("budgets_preset", "team")).toEqual({ kind: "select", options: ["conservative", "aggressive", "shared", "team"] });
    expect(fieldKind("verify.reviewer", "")).toMatchObject({ kind: "select", options: expect.arrayContaining(["", "claude", "codex"]) });
  });
});
