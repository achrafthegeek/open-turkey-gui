import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";

export default defineConfig({
  plugins: [svelte()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
    rollupOptions: {
      // Servido pelo próprio Wails em tempo de execução.
      external: ["/wails/runtime.js"],
    },
  },
});
