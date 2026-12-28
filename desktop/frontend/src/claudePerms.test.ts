import { describe, expect, it } from "vitest";
import { actionMessage } from "./claudePerms";

describe("actionMessage", () => {
  it.each([
    ["Edit(./.npmrc)", "edit_one", ".npmrc"],
    ["Edit(app/(auth)/page.tsx)", "edit_one", "app/(auth)/page.tsx"],
    ["Read(//srv/x.toml)", "read_one", "/srv/x.toml"],
    ["Edit(src/**)", "edit_path", "src"],
  ])("says which file %s is for", (rule, key, path) => {
    expect(actionMessage({ rule, action: "" })).toEqual({ key: `perms.action.${key}`, vars: { path } });
  });

  it("leaves a Read with a pattern as the tool's", () => {
    expect(actionMessage({ rule: "Read(src/**)", action: "" }).key).toBe("perms.action.tool");
  });
});
