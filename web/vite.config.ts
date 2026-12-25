import react from "@vitejs/plugin-react";
import { loadEnv, type Plugin } from "vite";
import { defineConfig } from "vitest/config";

function refuseDevAuthInProduction(mode: string, authMode: string): Plugin {
  return {
    name: "spotter-refuse-dev-auth-in-production",
    configResolved(resolved) {
      if (resolved.command === "build" && mode === "production" && authMode === "dev") {
        throw new Error(
          "W-A2 violation: refusing to create a production build with VITE_AUTH_MODE=dev. Use VITE_AUTH_MODE=firebase for production builds.",
        );
      }
    },
  };
}

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "VITE_");
  const authMode =
    process.env.VITE_AUTH_MODE ??
    env.VITE_AUTH_MODE ??
    (mode === "production" ? "firebase" : "dev");
  const apiProxyTarget =
    process.env.VITE_API_PROXY_TARGET ?? env.VITE_API_PROXY_TARGET ?? "http://localhost:8080";

  return {
    plugins: [react(), refuseDevAuthInProduction(mode, authMode)],
    server: {
      port: 5173,
      strictPort: false,
      proxy: {
        "/v1": {
          target: apiProxyTarget,
          changeOrigin: true,
        },
        "/health": {
          target: apiProxyTarget,
          changeOrigin: true,
        },
        "/dev-storage": {
          target: apiProxyTarget,
          changeOrigin: true,
        },
      },
    },
    test: {
      globals: true,
      environment: "jsdom",
      environmentOptions: {
        jsdom: {
          url: "http://localhost:3000",
        },
      },
      setupFiles: ["./src/test/setup.ts"],
      include: ["src/**/*.test.{ts,tsx}"],
      css: true,
    },
  };
});
