import { afterEach, describe, expect, it } from "vitest";
import type { VaultGraph, VaultNode } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import { setLanguage } from "./i18n";
import {
  BIG_GRAPH,
  graphLabel,
  NO_PROJECT,
  problemOf,
  projectLabel,
  buildGraphData,
  classifyVaultError,
  cycle,
  idOf,
  linkToNucleo,
  neighborMap,
  nodeRadius,
  nucleoId,
  projectCounts,
  shouldLabel,
  tipoMeta,
  truncateTitle,
} from "./vault";

afterEach(() => setLanguage("en"));

// Synthetic notes only: nothing here comes from a real vault.
const n = (id: string, over: Partial<VaultNode> = {}): VaultNode => ({ id, title: id, projeto: "", tipo: "", estado: "ativo", degree: 0, ...over });
const g = (nodes: VaultNode[], links: [string, string, boolean?][] = []): Pick<VaultGraph, "nodes" | "links"> => ({
  nodes,
  links: links.map(([source, target, estrutural]) => ({ source, target, estrutural: !!estrutural })),
});

const hub = (id: string, projeto: string, title = id) => n(id, { title, projeto, tipo: "projeto", degree: 5 });

describe("tipoMeta", () => {
  it("gives each tipo a colour and a shape, and an unknown or empty tipo a neutral one", () => {
    expect(tipoMeta("adr").shape).toBe("filled");
    expect(tipoMeta("projeto").shape).toBe("ring");
    expect(tipoMeta("arquivo").shape).toBe("hollow");
    expect(tipoMeta("").label).toBe("No type");
    expect(tipoMeta("whatever").label).toBe("No type");
    expect(tipoMeta(" ADR ").label).toBe("ADR"); // tolerant of case and spaces
  });
  it("never reuses a colour across tipos", () => {
    const colors = ["projeto", "modulo", "adr", "runbook", "estado", "arquivo", ""].map((t) => tipoMeta(t).color);
    expect(new Set(colors).size).toBe(colors.length);
  });
});

describe("nucleo", () => {
  const nodes = [hub("n", "Core", "Núcleo de Soluções Digitais"), hub("a", "A"), hub("b", "B"), n("a/x", { projeto: "A" })];
  it("finds the centre by its title, and none when absent", () => {
    expect(nucleoId(g(nodes))).toBe("n");
    expect(nucleoId(g(nodes.slice(1)))).toBeNull();
  });
  it("links every other project hub to it, once, as estrutural", () => {
    const out = linkToNucleo(g(nodes, [["b", "n"]]));
    const added = out.links!.filter((l) => l.estrutural);
    expect(added).toEqual([{ source: "a", target: "n", estrutural: true }]); // b already touches n
    expect(out.nodes).toBe(nodes);
  });
  it("is idempotent and leaves a graph with no centre alone", () => {
    const once = linkToNucleo(g(nodes));
    expect(linkToNucleo(once).links).toHaveLength(once.links!.length);
    const bare = g(nodes.slice(1));
    expect(linkToNucleo(bare)).toBe(bare);
  });
});

describe("buildGraphData", () => {
  const nodes = [hub("n", "Core", "Núcleo de Soluções Digitais"), hub("a", "A"), n("a/x", { projeto: "A" }), n("b/y", { projeto: "B" }), n("loose")];
  const graph = g(nodes, [["a", "a/x"], ["b/y", "a/x"], ["a/x", "ghost"]]);
  it("pins the centre at the origin and clones, never sharing objects with the input", () => {
    const d = buildGraphData(graph, null);
    const c = d.nodes.find((x) => x.id === "n")!;
    expect(c).toMatchObject({ centro: true, fx: 0, fy: 0 });
    expect(d.nodes[0]).not.toBe(nodes[0]);
    expect(d.center).toBe("n");
  });
  it("drops links to notes that are not there", () => {
    const d = buildGraphData(graph, null);
    expect(d.links.some((l) => idOf(l.target) === "ghost")).toBe(false);
  });
  it("filters by project and keeps only links inside it", () => {
    const d = buildGraphData(graph, "A");
    expect(d.nodes.map((x) => x.id).sort()).toEqual(["a", "a/x"]);
    expect(d.links).toHaveLength(1);
    expect(d.center).toBeNull();
  });
  it("treats a note without project as 'No project'", () => {
    expect(buildGraphData(graph, "No project").nodes.map((x) => x.id)).toEqual(["loose"]);
  });
});

describe("projectCounts", () => {
  it("counts and sorts, with the unassigned notes last", () => {
    expect(projectCounts([n("1", { projeto: "B" }), n("2", { projeto: "A" }), n("3"), n("4", { projeto: "A" })])).toEqual([
      ["A", 2],
      ["B", 1],
      ["No project", 1],
    ]);
  });
});

describe("neighborMap", () => {
  it("is symmetric and accepts ids or objects (the force layout swaps them in)", () => {
    const m = neighborMap([{ source: "a", target: { id: "b" } }, { source: { id: "c" }, target: "a" }]);
    expect([...(m.get("a") ?? [])].sort()).toEqual(["b", "c"]);
    expect([...(m.get("b") ?? [])]).toEqual(["a"]);
  });
});

describe("nodeRadius", () => {
  it("grows with degree and fixes the centre", () => {
    expect(nodeRadius(0, false)).toBeLessThan(nodeRadius(9, false));
    expect(nodeRadius(0, true)).toBe(nodeRadius(40, true));
    expect(nodeRadius(0, true)).toBeGreaterThan(nodeRadius(40, false));
  });
});

describe("truncateTitle", () => {
  it("cuts long titles with an ellipsis and leaves short ones", () => {
    expect(truncateTitle("short")).toBe("short");
    const t = truncateTitle("x".repeat(80));
    expect(t.length).toBe(34);
    expect(t.endsWith("…")).toBe(true);
  });
});

describe("shouldLabel", () => {
  const base = { centro: false, hub: false, hasFocus: false, focus: false, neighbor: false, fewNeighbors: true, pulsing: false, degree: 0, scale: 1 };
  it("always names the centre, hubs, the focused node and the pulsing one", () => {
    expect(shouldLabel({ ...base, centro: true })).toBe(true);
    expect(shouldLabel({ ...base, hub: true })).toBe(true);
    expect(shouldLabel({ ...base, hasFocus: true, focus: true, neighbor: true })).toBe(true);
    expect(shouldLabel({ ...base, pulsing: true })).toBe(true);
  });
  it("names the rest only when zoomed in enough to read", () => {
    expect(shouldLabel(base)).toBe(false);
    expect(shouldLabel({ ...base, scale: 3.3 })).toBe(true);
    expect(shouldLabel({ ...base, degree: 12, scale: 1.2 })).toBe(true);
    expect(shouldLabel({ ...base, degree: 6, scale: 1.5 })).toBe(false);
    expect(shouldLabel({ ...base, degree: 6, scale: 2.1 })).toBe(true);
  });
  it("names neighbours of the focus unless there are too many to read, then only when zoomed", () => {
    expect(shouldLabel({ ...base, neighbor: true, hasFocus: true })).toBe(true);
    expect(shouldLabel({ ...base, neighbor: true, hasFocus: true, fewNeighbors: false })).toBe(false);
    expect(shouldLabel({ ...base, neighbor: true, hasFocus: true, fewNeighbors: false, scale: 2.5 })).toBe(true);
  });
  it("a big graph threshold exists", () => {
    expect(BIG_GRAPH).toBe(800);
  });
});

describe("classifyVaultError", () => {
  it("recognises a rejected token, a forbidden route and a rate limit with its wait", () => {
    expect(classifyVaultError("the vault rejected the token (401): save a new one in Settings")).toMatchObject({ kind: "token" });
    expect(classifyVaultError("this route is not allowed for this token (403)")).toMatchObject({ kind: "forbidden" });
    expect(classifyVaultError("the vault is rate limiting this app (429): try again in 12 seconds")).toMatchObject({ kind: "rate", waitSeconds: 12 });
    expect(classifyVaultError("the vault is rate limiting this app (429): try again in 1 second")).toMatchObject({ kind: "rate", waitSeconds: 1 });
    expect(classifyVaultError("the vault is rate limiting this app (429): try again shortly")).toMatchObject({ kind: "rate", waitSeconds: 0 });
  });
  it("recognises not configured and network failures", () => {
    expect(classifyVaultError("the vault is not configured: add its address and token in Settings").kind).toBe("unconfigured");
    expect(classifyVaultError("could not reach the vault (network error)").kind).toBe("network");
    expect(classifyVaultError("the vault did not answer in time").kind).toBe("network");
  });
  it("keeps the backend's sentence for anything else, and a fallback for nothing", () => {
    expect(classifyVaultError("the vault answered with an error (500)")).toMatchObject({ kind: "other", text: "the vault answered with an error (500)" });
    expect(classifyVaultError("").text).not.toBe("");
  });
  it("never passes a long message through (it could be a body)", () => {
    expect(classifyVaultError("x".repeat(2000)).text.length).toBeLessThanOrEqual(240);
  });
});

describe("cycle", () => {
  it("steps through a list with wrap-around, and starts at the first (or last) from nothing", () => {
    expect(cycle(["a", "b", "c"], "a", 1)).toBe("b");
    expect(cycle(["a", "b", "c"], "c", 1)).toBe("a");
    expect(cycle(["a", "b", "c"], "a", -1)).toBe("c");
    expect(cycle(["a", "b", "c"], null, 1)).toBe("a");
    expect(cycle(["a", "b", "c"], "zzz", -1)).toBe("c");
    expect(cycle([], "a", 1)).toBeNull();
  });
});

describe("in Spanish and Portuguese", () => {
  // A *Coded error as Wails throws it (desktop/coded.go).
  const coded = (message: string, code: string, params?: Record<string, string>) => Object.assign(new Error(message), { cause: { code, params } });

  it("names the tipos and the notes without a project", () => {
    setLanguage("es");
    expect([tipoMeta("projeto").label, tipoMeta("arquivo").label, tipoMeta("").label]).toEqual(["Proyecto", "Archivo", "Sin tipo"]);
    setLanguage("pt");
    expect(projectLabel(NO_PROJECT)).toBe("Sem projeto");
    expect(projectLabel("Onboard")).toBe("Onboard"); // a project's name is data
  });

  it("tells a coded failure by its code and says it in the current language, with the wait's plural", () => {
    setLanguage("pt");
    expect(problemOf(coded("the vault is rate limiting this app (429): try again in 1 second", "vault.rate_limited_for", { seconds: "1" }))).toEqual({
      kind: "rate",
      text: "o vault está limitando as requisições deste app (429): tente de novo em 1 segundo",
      waitSeconds: 1,
    });
    setLanguage("es");
    expect(problemOf(coded("x", "vault.rate_limited_for", { seconds: "12" })).text).toBe("el vault está limitando las solicitudes de esta app (429): inténtalo de nuevo en 12 segundos");
    expect(problemOf(coded("the vault rejected the token (401): save a new one in Settings", "vault.unauthorized"))).toMatchObject({ kind: "token", text: "el vault rechazó el token (401): guarda uno nuevo en Ajustes" });
    expect(problemOf(coded("could not reach the vault (network error)", "vault.unreachable")).kind).toBe("network");
    expect(problemOf(new Error("")).text).toBe("No se pudo leer el vault.");
  });

  it("describes the graph for a screen reader with plurals", () => {
    setLanguage("pt");
    expect(graphLabel(1, 2)).toBe("Grafo de documentos, 1 nota e 2 links. As setas movem entre notas ligadas, mais e menos dão zoom, 0 enquadra o grafo. A lista de notas tem as mesmas notas em texto.");
    setLanguage("es");
    expect(graphLabel(3, 1).startsWith("Grafo de documentos, 3 notas y 1 enlace.")).toBe(true);
  });
});
