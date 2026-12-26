import { describe, expect, it } from "vitest"
import { evidenceSuiteKey, type Evidence } from "@/lib/evidence"

const e2e = { passed: 3, failed: 0, flaky: 0, skipped: 0 }

describe("evidenceSuiteKey", () => {
  it("labels the suite of the manifest's E2E", () => {
    expect(evidenceSuiteKey({ e2e: { ...e2e, suite: "smoke" } } as Evidence)).toBe("tests.suite_smoke")
    expect(evidenceSuiteKey({ e2e: { ...e2e, suite: "full" } } as Evidence)).toBe("tests.suite_full")
  })

  it("has none for an old manifest or one with no E2E", () => {
    expect(evidenceSuiteKey({ e2e } as Evidence)).toBeUndefined()
    expect(evidenceSuiteKey({} as Evidence)).toBeUndefined()
  })
})
