import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import wails from "@wailsio/runtime/plugins/vite";

// The build lands in dist/app, not dist: dist/README.md stays tracked so
// `//go:embed all:frontend/dist` compiles (and the Go tests run) before any
// frontend build, the same way internal/dashboard/dist works.
export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
    // The graph shares the dashboard's layout (web/src/lib/graphLayout.ts);
    // dev serves only these two places.
    fs: { allow: [".", "../../web/src/lib"] },
  },
  build: {
    outDir: "dist/app",
    emptyOutDir: true,
  },
  plugins: [react(), tailwindcss(), wails("./bindings")],
});
