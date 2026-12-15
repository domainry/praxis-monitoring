import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [react()],
  define: { "process.env.NODE_ENV": JSON.stringify("production") },
  build: {
    emptyOutDir: true,
    lib: {
      entry: "src/index.tsx",
      formats: ["es"],
      fileName: () => "praxis-monitoring-module.v0.1.15.js",
    },
    outDir: "../backend/internal/httpapi/frontendmodule/assets",
    rollupOptions: { output: { inlineDynamicImports: true } },
  },
});
