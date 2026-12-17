// Spike page: the same three components in two visual stacks, side by side.
// Query params (for screenshots): ?theme=light|dark&map=0 (OpenUI defaults).
import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import "./spike.css";
import { OpenUIColumn } from "./a-openui/OpenUIColumn";
import { RechartsColumn } from "./b-recharts/RechartsColumn";

const params = new URLSearchParams(location.search);

function Page() {
  const [theme, setTheme] = useState<"light" | "dark">(params.get("theme") === "light" ? "light" : "dark");
  const [mapTokens, setMapTokens] = useState(params.get("map") !== "0");
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);
  return (
    <div className="min-h-full bg-bg p-6 text-fg">
      <header className="mb-5 flex items-center justify-between">
        <div>
          <h1 className="text-base font-semibold">Generative-UI visuals — spike (do not merge)</h1>
          <p className="text-xs text-muted-fg">Same static data, same three components. A: OpenUI · B: Recharts + TanStack Table on the app's tokens.</p>
        </div>
        <div className="flex items-center gap-3 text-xs">
          <label className="flex items-center gap-1.5">
            <input type="checkbox" checked={mapTokens} onChange={(e) => setMapTokens(e.target.checked)} />
            A: map app tokens
          </label>
          <button
            type="button"
            className="rounded-md border border-line-strong px-3 py-1.5 hover:bg-hover"
            onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
          >
            {theme === "dark" ? "Light" : "Dark"} theme
          </button>
        </div>
      </header>
      <div className="grid grid-cols-2 gap-6">
        <div>
          <h2 className="mb-2 text-2xs font-semibold tracking-wider text-muted-fg uppercase">A · OpenUI {mapTokens ? "(app tokens)" : "(defaults)"}</h2>
          <OpenUIColumn mode={theme} mapTokens={mapTokens} />
        </div>
        <div>
          <h2 className="mb-2 text-2xs font-semibold tracking-wider text-muted-fg uppercase">B · Recharts + TanStack Table</h2>
          <RechartsColumn />
        </div>
      </div>
    </div>
  );
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Page />
  </StrictMode>,
);
