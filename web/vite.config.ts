/// <reference types="vitest/config" />
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";
import { splash } from "./splash.ts";

const here = dirname(fileURLToPath(import.meta.url));
const dist = join(here, "dist");

// The build empties dist, taking the committed dist/.gitkeep with it (go:embed needs the folder
// in a fresh checkout); this puts it back once the bundle is written.
function keepDist(): Plugin {
  return {
    name: "code-factory-keep-dist",
    apply: "build",
    closeBundle() {
      mkdirSync(dist, { recursive: true });
      writeFileSync(join(dist, ".gitkeep"), "");
    },
  };
}

export default defineConfig({
  plugins: [react(), splash(), keepDist()],
  build: {
    outDir: dist,
    emptyOutDir: true,
    assetsDir: "assets",
    rolldownOptions: {
      // The console, and the wall display (GET /display): a page of its own, with none of the terminal's code.
      input: { index: join(here, "index.html"), display: join(here, "display.html") },
      // Everything flat in assets/, each name starting with a letter or digit (the server's
      // /assets/{file} route) and hashed (served as immutable).
      output: {
        entryFileNames: "assets/[name]-[hash].js",
        chunkFileNames: "assets/chunk-[hash].js",
        assetFileNames: "assets/asset-[name]-[hash][extname]",
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      "/api": {
        target: process.env.CODE_FACTORY_URL ?? "http://127.0.0.1:7390",
        ws: true,
      },
    },
  },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["src/test/setup.ts"],
    coverage: {
      provider: "v8",
      include: ["src/**/*.{ts,tsx}"],
      exclude: ["src/**/*.test.{ts,tsx}", "src/test/**", "src/main.tsx"],
      reporter: ["text", "json-summary"],
    },
  },
});
