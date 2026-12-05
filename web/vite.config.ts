import path from "path";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
    plugins: [react()],
    resolve: { alias: { "@": path.resolve(import.meta.dirname, "./src") } },
    // 构建产物由 Go embed 内嵌进单 exe
    build: { outDir: "dist", chunkSizeWarningLimit: 1500 },
    server: {
        proxy: {
            // 开发模式代理到本地网关
            "/api": process.env.EGRESS_GATEWAY_DEV_API ?? "http://127.0.0.1:18080"
        }
    }
});
