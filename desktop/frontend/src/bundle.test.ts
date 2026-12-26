import { describe, expect, it } from "vitest";

// NFR-5: Monaco lives in a lazy chunk. Nothing main.tsx imports statically
// may reach monaco-editor or shell/monacoSetup; a dynamic import() is the only
// way in. Likewise TanStack Table and Recharts, which only the chat's
// components use, from their lazy chunk (shell/show/bodies.tsx, PRD 004 D7),
// and xterm.js from the terminal's (shell/TerminalPane.tsx, #882). Sources are read with Vite's glob (no Node types in this project).

const sources = import.meta.glob<string>("./**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true });

const FORBIDDEN = /^monaco-editor(\/|$)|(^|\/)monacoSetup$|^@tanstack\/react-table(\/|$)|^recharts(\/|$)|^@xterm\//;
const SUFFIXES = ["", ".ts", ".tsx", "/index.ts", "/index.tsx"];

/** Static `import … from "x"`, `export … from "x"` and `import "x"` specifiers; `import("x")` is skipped. */
export function staticImports(src: string): string[] {
  const code = src.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  const out: string[] = [];
  const re = /(?:^|[\n;])\s*(?:import|export)\s+(?:type\s+)?(?:[^"';]*?\s+from\s+)?["']([^"']+)["']/g;
  for (let m = re.exec(code); m; m = re.exec(code)) out.push(m[1]);
  return out;
}

/** "./shell" + "../x" → "./x": a relative specifier resolved against the importing file's folder. */
function join(fromFile: string, spec: string): string {
  const parts = fromFile.split("/").slice(0, -1);
  for (const seg of spec.split("/")) {
    if (seg === "..") parts.pop();
    else if (seg !== ".") parts.push(seg);
  }
  const p = parts.join("/");
  return p.startsWith(".") ? p : `./${p}`;
}

/** The modules reached from entry through relative static imports, and the forbidden imports met on the way. */
export function reach(entry: string, files: Record<string, string> = sources): { seen: string[]; offenders: string[] } {
  const seen = new Set<string>();
  const offenders: string[] = [];
  const walk = (file: string) => {
    if (seen.has(file)) return;
    seen.add(file);
    for (const spec of staticImports(files[file] ?? "")) {
      if (!spec.startsWith(".")) {
        if (FORBIDDEN.test(spec)) offenders.push(`${file} imports ${spec}`);
        continue;
      }
      const base = join(file, spec);
      if (FORBIDDEN.test(base)) {
        offenders.push(`${file} imports ${spec}`);
        continue;
      }
      const next = SUFFIXES.map((s) => base + s).find((p) => p in files);
      if (next) walk(next);
    }
  };
  walk(entry);
  return { seen: [...seen], offenders };
}

describe("staticImports", () => {
  it("sees static imports and re-exports, not import() calls", () => {
    const src = `import a from "./a";\nimport type { B } from "./b";\nimport "./c";\nexport * from "./d";\nconst e = import("./e");\n// import x from "./f";\n`;
    expect(staticImports(src)).toEqual(["./a", "./b", "./c", "./d"]);
  });
});

describe("reach", () => {
  it("finds a static path to monacoSetup and ignores a dynamic one", () => {
    const files = {
      "./main.tsx": `import "./a";`,
      "./a.ts": `import { x } from "./shell/b";\nconst lazy = import("./shell/monacoSetup");`,
      "./shell/b.ts": `import "./monacoSetup";`,
      "./shell/monacoSetup.ts": `import * as m from "monaco-editor";`,
    };
    expect(reach("./main.tsx", files).offenders).toEqual(["./shell/b.ts imports ./monacoSetup"]);
  });
});

describe("reach and the chat's components", () => {
  it("finds a static path to @tanstack/react-table (D7)", () => {
    const files = {
      "./main.tsx": `import "./shell/show/ShowItem";`,
      "./shell/show/ShowItem.tsx": `const Body = lazy(() => import("./bodies"));\nimport { x } from "./DataTable";`,
      "./shell/show/DataTable.tsx": `import { useTable } from "@tanstack/react-table";`,
    };
    expect(reach("./main.tsx", files).offenders).toEqual(["./shell/show/DataTable.tsx imports @tanstack/react-table"]);
  });
});

describe("reach and the spend chart", () => {
  it("finds a static path to recharts (D7, F10)", () => {
    const files = {
      "./main.tsx": `import "./shell/show/ShowItem";`,
      "./shell/show/ShowItem.tsx": `import { SpendChart } from "./SpendChart";`,
      "./shell/show/SpendChart.tsx": `import { BarChart } from "recharts";`,
    };
    expect(reach("./main.tsx", files).offenders).toEqual(["./shell/show/SpendChart.tsx imports recharts"]);
  });
});

describe("the main bundle", () => {
  it("reaches the app but never monaco-editor, monacoSetup, @tanstack/react-table, recharts or xterm.js (NFR-5, PRD 004 D7)", () => {
    const { seen, offenders } = reach("./main.tsx");
    expect(seen.length).toBeGreaterThan(10);
    expect(offenders).toEqual([]);
  });
});

describe("the main bundle and Settings", () => {
  it("never reaches the Settings page statically: it loads when first opened", () => {
    const { seen } = reach("./main.tsx");
    const settings = seen.filter((f) => /^\.\/shell\/Settings[A-Z]?\w*\.tsx$/.test(f) || f.startsWith("./shell/settingsRows/"));
    expect(settings).toEqual([]);
  });
});

describe("the main bundle and the Quality page", () => {
  it("never reaches the Quality page or its CI, Review, Delivery and Tests views statically: they load when first opened", () => {
    const { seen } = reach("./main.tsx");
    const quality = seen.filter((f) => ["./shell/Quality.tsx", "./shell/Delivery.tsx", "./shell/TestsView.tsx", "./shell/Packages.tsx", "./packages.ts", "./i18n/packages.ts"].includes(f));
    expect(quality).toEqual([]);
  });
});

describe("the main bundle and the quit question", () => {
  it("listens for it from main.tsx but never reaches its dialog or texts statically", () => {
    const { seen } = reach("./main.tsx");
    expect(seen).toContain("./quit.ts");
    // i18n/parts/quit.ts is reached by index.ts's `import type`, which the build erases.
    expect(seen.filter((f) => ["./shell/QuitDialog.tsx", "./i18n/quit.ts"].includes(f))).toEqual([]);
  });
});
