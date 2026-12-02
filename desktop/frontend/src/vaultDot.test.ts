import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import { vaultDot } from "./vaultDot";

afterEach(() => setLanguage("en"));

describe("vaultDot", () => {
  it("is green when configured and the last check reached the site", () => {
    const d = vaultDot({ configured: true, reachable: true, error: "" });
    expect(d.state).toBe("ok");
    expect(d.opensSettings).toBe(false);
    expect(d.title).toMatch(/connected/i);
  });

  it("is green when configured and nothing has asked the site yet", () => {
    const d = vaultDot({ configured: true, reachable: null, error: "" });
    expect(d.state).toBe("ok");
    expect(d.opensSettings).toBe(false);
    expect(d.title).toMatch(/not checked/i);
  });

  it("is amber with the reason when configured but the last check failed", () => {
    const d = vaultDot({ configured: true, reachable: false, error: "401 Unauthorized" });
    expect(d.state).toBe("failing");
    expect(d.opensSettings).toBe(false);
    expect(d.title).toContain("401 Unauthorized");
  });

  it("is amber without a reason when the failure gave none", () => {
    const d = vaultDot({ configured: true, reachable: false, error: "  " });
    expect(d.state).toBe("failing");
    expect(d.title).toMatch(/last check failed/i);
    expect(d.title).not.toMatch(/:\s*$/);
  });

  it("is muted and sends to Settings when the vault is not configured", () => {
    const d = vaultDot({ configured: false, reachable: null, error: "" });
    expect(d.state).toBe("off");
    expect(d.opensSettings).toBe(true);
    expect(d.title).toMatch(/settings/i);
  });

  it("is muted but opens the graph tab while the status is still unknown", () => {
    const d = vaultDot(null);
    expect(d.state).toBe("off");
    expect(d.opensSettings).toBe(false);
  });
});

describe("vaultDot in Spanish and Portuguese", () => {
  it("says the last check's coded reason in the current language", () => {
    const st = { configured: true, reachable: false, error: "the vault did not answer in time", errorCode: "vault.timeout" };
    expect(vaultDot(st).title).toBe("NSD vault: last check failed: the vault did not answer in time");
    setLanguage("es");
    expect(vaultDot(st).title).toBe("Vault NSD: la última comprobación falló: el vault no respondió a tiempo");
    setLanguage("pt");
    expect(vaultDot({ configured: false, reachable: null, error: "" }).title).toBe("Vault NSD não configurado: clique para configurá-lo em Ajustes");
    expect(vaultDot({ ...st, errorCode: "vault.http_error", errorParams: { status: "502" } }).title).toBe("Vault NSD: a última verificação falhou: o vault respondeu com um erro (502)");
  });
});
