import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// base: "./" 让资源用相对路径，后端从 / 或子路径挂载都能跑
export default defineConfig({
  base: "./",
  plugins: [react()],
  resolve: { dedupe: ["react", "react-dom", "lucide-react"] },
  server: {
    port: 5191,
    proxy: {
      "/api": "http://127.0.0.1:9091",
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    assetsDir: "assets",
    chunkSizeWarningLimit: 900,
  },
});
