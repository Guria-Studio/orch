import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import { codedText, errorText } from "./coded";

afterEach(() => setLanguage("en"));

// What a bound method's *Coded error looks like once Wails has thrown it: the
// English sentence as message, {code, params} as cause (desktop/coded.go).
const thrown = (message: string, cause?: unknown) => Object.assign(new Error(message), { cause });

describe("errorText", () => {
  it("is the message when there is no code, or one the dictionary lacks", () => {
    expect(errorText(new Error("boom"))).toBe("boom");
    expect(errorText("plain")).toBe("plain");
    expect(errorText(thrown("as sent", { code: "no.such_code" }))).toBe("as sent");
    expect(errorText(thrown("as sent", "not an object"))).toBe("as sent");
  });

  it("translates the cause's code with its params", () => {
    const err = thrown("port 5173 is not listening in this project", { code: "share.not_listening", params: { port: "5173" } });
    expect(errorText(err)).toBe("port 5173 is not listening in this project: start its server, then share again");
    setLanguage("es");
    expect(errorText(err)).toBe("el puerto 5173 no está escuchando en este proyecto: inicia su servidor y vuelve a compartir");
    setLanguage("pt");
    expect(errorText(err)).toBe("a porta 5173 não está escutando neste projeto: inicie o servidor e compartilhe de novo");
  });
});

describe("codedText", () => {
  it("translates a struct's code and params, else keeps the Go text", () => {
    setLanguage("es");
    expect(codedText("share.limit", { max: "5" }, "5 ports are already shared")).toBe("ya hay 5 puertos compartidos: detén uno antes de compartir otro");
    expect(codedText("", null, "as sent")).toBe("as sent");
    expect(codedText(undefined, { port: undefined }, "as sent")).toBe("as sent");
  });
});

describe("a server that is offline", () => {
  it("has its state translated", () => {
    setLanguage("es");
    const text = codedText("remote.offline", { server: "Lab", state: "offline", since: "ayer" }, "x");
    setLanguage("en");
    expect(text).toContain("(sin conexión desde ayer)");
    expect(text).not.toContain("offline");
  });
});
