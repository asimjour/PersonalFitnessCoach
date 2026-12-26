export type AuthMode = "firebase" | "dev";

export interface FirebaseWebConfig {
  apiKey: string;
  authDomain: string;
  projectId: string;
  appId: string;
}

export interface AppConfig {
  authMode: AuthMode;
  enableTestHooks: boolean;
  firebase: FirebaseWebConfig;
}

function resolveAuthMode(): AuthMode {
  const raw = import.meta.env.VITE_AUTH_MODE;
  const mode = import.meta.env.MODE;
  const resolved: AuthMode =
    raw === "dev" || raw === "firebase" ? raw : mode === "production" ? "firebase" : "dev";

  if (import.meta.env.PROD && mode !== "test" && resolved === "dev") {
    throw new Error("W-A2 violation: dev auth mode is forbidden in production builds.");
  }
  return resolved;
}

function resolveEnableTestHooks(): boolean {
  const mode = import.meta.env.MODE;
  const raw = import.meta.env.VITE_ENABLE_TEST_HOOKS;
  const requested = raw === "1" || raw === "true";

  if (import.meta.env.PROD && mode !== "test") {
    if (requested) {
      throw new Error("WT-2 violation: VITE_ENABLE_TEST_HOOKS is forbidden in production builds.");
    }
    return false;
  }
  return mode === "test" || requested;
}

export const appConfig: AppConfig = {
  authMode: resolveAuthMode(),
  enableTestHooks: resolveEnableTestHooks(),
  firebase: {
    apiKey: import.meta.env.VITE_FIREBASE_API_KEY ?? "",
    authDomain: import.meta.env.VITE_FIREBASE_AUTH_DOMAIN ?? "",
    projectId: import.meta.env.VITE_FIREBASE_PROJECT_ID ?? "",
    appId: import.meta.env.VITE_FIREBASE_APP_ID ?? "",
  },
};
