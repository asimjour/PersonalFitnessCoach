import react from "@vitejs/plugin-react";
import { loadEnv, type Plugin } from "vite";
import { defineConfig } from "vitest/config";

function refuseUnsafeProductionFlags(
  mode: string,
  authMode: string,
  enableTestHooks: string | undefined,
): Plugin {
  return {
    name: "spotter-refuse-unsafe-production-flags",
    configResolved(resolved) {
      if (resolved.command === "build" && mode === "production") {
        if (authMode === "dev") {
          throw new Error(
            "W-A2 violation: refusing to create a production build with VITE_AUTH_MODE=dev. Use VITE_AUTH_MODE=firebase for production builds.",
          );
        }
        if (enableTestHooks === "1" || enableTestHooks === "true") {
          throw new Error(
            "WT-2 violation: refusing to create a production build with VITE_ENABLE_TEST_HOOKS enabled.",
          );
        }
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
  const enableTestHooks = process.env.VITE_ENABLE_TEST_HOOKS ?? env.VITE_ENABLE_TEST_HOOKS;
  const apiProxyTarget =
    process.env.VITE_API_PROXY_TARGET ?? env.VITE_API_PROXY_TARGET ?? "http://localhost:8080";

  const proxy = {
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
  };

  return {
    plugins: [react(), refuseUnsafeProductionFlags(mode, authMode, enableTestHooks)],
    server: {
      port: 5173,
      strictPort: false,
      proxy,
    },
    preview: {
      port: 5174,
      strictPort: false,
      proxy,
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
      testTimeout: 15_000,
    },
  };
});
