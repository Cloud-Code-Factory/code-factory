// PROTOTYPE, throwaway: npm run prototype
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";
export default defineConfig({ plugins: [react()], server: { port: 5188, strictPort: true, open: false, fs: { allow: [".."] } } });
