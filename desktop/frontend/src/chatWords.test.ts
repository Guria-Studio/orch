import { afterEach, describe, expect, it } from "vitest";
import { permissionLabel, stopReasonText } from "./chatView";
import { setLanguage } from "./i18n";

afterEach(() => setLanguage("en"));

describe("the words an agent sends over ACP", () => {
  it("names a standard permission option in the person's language", () => {
    setLanguage("es");
    expect(permissionLabel({ kind: "allow_once", name: "Allow once" })).toBe("Permitir una vez");
    expect(permissionLabel({ kind: "allow_once", name: "Allow" })).toBe("Permitir una vez");
    expect(permissionLabel({ kind: "allow_always", name: "Always Allow" })).toBe("Permitir siempre");
    expect(permissionLabel({ kind: "reject_once", name: "Reject" })).toBe("Rechazar");
    expect(permissionLabel({ kind: "reject_always", name: "Always reject" })).toBe("Rechazar siempre");
    setLanguage("pt");
    expect(permissionLabel({ kind: "allow_once", name: "Allow once" })).toBe("Permitir uma vez");
  });

  // A name that says more than the kind does, or does not match it, is what the
  // person is asked to allow: it is shown as it came.
  it("leaves any other name as it came", () => {
    setLanguage("es");
    for (const o of [
      { kind: "allow_always", name: "Always allow all edits this session" },
      { kind: "allow_once", name: "Always allow" },
      { kind: "other", name: "Allow once" },
    ])
      expect(permissionLabel(o)).toBe(o.name);
    setLanguage("en");
    expect(permissionLabel({ kind: "allow_once", name: "Allow" })).toBe("Allow");
  });

  // The kind and the reason are strings the agent sends: the name of something
  // every object inherits is as unknown as any other.
  it("takes a kind named like an inherited property as unknown", () => {
    setLanguage("es");
    for (const kind of ["constructor", "toString", "__proto__"]) expect(permissionLabel({ kind, name: "Allow once" })).toBe("Allow once");
  });

  it("takes a stop reason named like an inherited property as unknown", () => {
    setLanguage("es");
    for (const reason of ["constructor", "toString", "__proto__"]) expect(stopReasonText(reason)).toBe(reason);
  });

  it("names a known stop reason, and leaves an unknown one", () => {
    setLanguage("es");
    expect(["cancelled", "max_tokens", "max_turn_requests", "refusal", "something_new"].map(stopReasonText)).toEqual([
      "cancelado",
      "se alcanzó el límite de tokens",
      "se alcanzó el límite de solicitudes del turno",
      "el agente se negó a continuar",
      "something_new",
    ]);
    setLanguage("en");
    expect(stopReasonText("max_tokens")).toBe("max_tokens");
  });
});
