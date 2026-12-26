import { afterEach, describe, expect, it } from "vitest";
import { setLanguage, t } from "./i18n";
import "./i18n/openModels";
import { causeWords, hasSmallRoute, idleWarning, stateKey, type OpenServer } from "./openModels";

afterEach(() => setLanguage("en"));

const server = (over: Partial<OpenServer> = {}): OpenServer => ({ server: "http://10.0.0.2:8000", state: "up", routes: ["pi/small"], running: 0, pending: 0, idle_s: 600, ...over });

describe("the state of an open model's server", () => {
  it("says answering or down, and nothing for a state it does not know", () => {
    expect(t(stateKey("up")!)).toBe("Server answering");
    expect(t(stateKey("down")!)).toBe("Server down");
    expect(stateKey("warming")).toBeNull();
  });

  it("warns after ten minutes unused, on a server that answers and runs nothing", () => {
    expect(idleWarning(server())).toBe("The server has been unused for 10m. If you pay by the hour, turn it off");
    for (const quiet of [server({ idle_s: 599 }), server({ idle_s: null }), server({ running: 1 }), server({ state: "down" })]) expect(idleWarning(quiet)).toBeNull();
  });

  it("is shown for a project with a small route only", () => {
    expect(hasSmallRoute({ routes: [{ task_size: "small" }, {}] })).toBe(true);
    expect(hasSmallRoute({ routes: [{}] })).toBe(false);
    expect(hasSmallRoute({})).toBe(false);
  });
});

describe("why a task was handed over", () => {
  it.each([
    ["attempt", "the agent kept failing"],
    ["verify", "checks kept failing"],
    ["failed", "the agent kept failing"],
    ["timeout", "it ran out of time"],
    ["stalled", "cut while silent"],
    ["looping", "cut while repeating itself"],
    ["ci", "CI kept failing"],
    ["something new", "it could not do it"],
  ])("%s", (cause, words) => expect(causeWords(cause)).toBe(words));

  it("is said in the app's language", () => {
    setLanguage("es");
    expect(causeWords("attempt")).toBe("el agente siguió fallando");
  });
});
