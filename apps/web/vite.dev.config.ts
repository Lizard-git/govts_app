// Local development only: serves the client over http://localhost and proxies
// the API, WebSocket and attachments to a running HTTPS gateway.
// SONORYX_GATEWAY=https://127.0.0.1:8443 npx vite --config vite.dev.config.ts
import { defineConfig, mergeConfig } from "vite";
import base from "./vite.config.ts";

const gateway = process.env.SONORYX_GATEWAY ?? "https://127.0.0.1:8443";

export default mergeConfig(base, defineConfig({
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": {
        target: gateway,
        secure: false,
        changeOrigin: true,
        ws: true,
        headers: { Origin: gateway },
        configure: (proxy) => {
          proxy.on("proxyReqWs", (request) => request.setHeader("Origin", gateway));
          // The gateway's cookies are Secure; Chromium keeps them on http://localhost too.
        },
      },
    },
  },
}));
