import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
  build: {
    rollupOptions: {
      output: {
        manualChunks: {
          lessons: ["./src/learn/catalog.ts"],
          pickers: ["@base-ui/react/select"],
        },
      },
    },
  },
  plugins: [react(), tailwindcss()],
});
