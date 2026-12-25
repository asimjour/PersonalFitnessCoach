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

export const appConfig: AppConfig = {
  authMode: resolveAuthMode(),
  enableTestHooks:
    import.meta.env.MODE === "test" || import.meta.env.VITE_ENABLE_TEST_HOOKS === "1",
  firebase: {
    apiKey: import.meta.env.VITE_FIREBASE_API_KEY ?? "",
    authDomain: import.meta.env.VITE_FIREBASE_AUTH_DOMAIN ?? "",
    projectId: import.meta.env.VITE_FIREBASE_PROJECT_ID ?? "",
    appId: import.meta.env.VITE_FIREBASE_APP_ID ?? "",
  },
};
