import { describe, expect, it } from "vitest"
import { suiteKey } from "@/lib/tests"

describe("suiteKey", () => {
  it("labels each suite a run names, and nothing for an old run", () => {
    expect(suiteKey("smoke")).toBe("tests.suite_smoke")
    expect(suiteKey("full")).toBe("tests.suite_full")
    expect(suiteKey(undefined)).toBeUndefined()
    expect(suiteKey("")).toBeUndefined()
  })
})
