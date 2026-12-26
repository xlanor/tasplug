import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [react()],
  build: { outDir: "../internal/page/dist", emptyOutDir: true },
  server: { proxy: { "/api": "http://localhost:8080", "/auth": "http://localhost:8080" } },
});
