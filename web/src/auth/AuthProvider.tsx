import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { useQueryClient } from "@tanstack/react-query";
import type { User } from "firebase/auth";
import { appConfig } from "../config";
import { configureApiAuth } from "../api/client";
import { useEventPoller } from "../api/events";
import { meKeys, useMeQuery, type Actor, type MeResponse } from "../api/queries/me";
import { clearAppLocalStorage, clearDevToken, getDevToken, setDevToken } from "../lib/storage";
import {
  signInWithEmail,
  signInWithGoogle,
  signOutFirebase,
  signUpWithEmail,
  subscribeFirebaseUser,
} from "./firebase";

export type RoleHome = "/app" | "/coach" | "/admin" | "/signin";

export function homePathForRole(role: Actor["role"] | undefined): RoleHome {
  switch (role) {
    case "client":
      return "/app";
    case "coach":
      return "/coach";
    case "admin":
      return "/admin";
    default:
      return "/signin";
  }
}

export interface AuthContextValue {
  authMode: "firebase" | "dev";
  isReady: boolean;
  isSignedIn: boolean;
  me: MeResponse | null;
  meLoading: boolean;
  meError: unknown;
  refetchMe: () => void;
  signInDev: (uid: string, email: string, displayName?: string) => void;
  signInGoogle: () => Promise<void>;
  signInEmailPassword: (email: string, password: string, createAccount?: boolean) => Promise<void>;
  signOut: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const authMode = appConfig.authMode;

  const [devToken, setDevTokenState] = useState<string | null>(() =>
    authMode === "dev" ? getDevToken() : null,
  );
  const [firebaseUser, setFirebaseUser] = useState<User | null>(null);
  const [firebaseReady, setFirebaseReady] = useState<boolean>(authMode !== "firebase");

  const devTokenRef = useRef<string | null>(devToken);
  devTokenRef.current = devToken;

  const firebaseUserRef = useRef<User | null>(firebaseUser);
  firebaseUserRef.current = firebaseUser;

  useEffect(() => {
    if (authMode !== "firebase") {
      return;
    }
    try {
      const unsubscribe = subscribeFirebaseUser((user) => {
        setFirebaseUser(user);
        setFirebaseReady(true);
      });
      return unsubscribe;
    } catch {
      setFirebaseReady(true);
      return undefined;
    }
  }, [authMode]);

  const signOut = useCallback(async () => {
    if (authMode === "dev") {
      clearDevToken();
      setDevTokenState(null);
    } else if (firebaseUserRef.current) {
      await signOutFirebase();
      setFirebaseUser(null);
    }
    clearAppLocalStorage();
    queryClient.clear();
  }, [authMode, queryClient]);

  useEffect(() => {
    configureApiAuth({
      getToken: async (forceRefresh = false) => {
        if (authMode === "dev") {
          return devTokenRef.current;
        }
        const user = firebaseUserRef.current;
        if (!user) {
          return null;
        }
        return user.getIdToken(forceRefresh);
      },
      onUnauthorized: async () => {
        await signOut();
      },
    });
    return () => {
      configureApiAuth(null);
    };
  }, [authMode, signOut]);

  const hasCredential = authMode === "dev" ? Boolean(devToken) : Boolean(firebaseUser);
  const isReady = authMode === "dev" ? true : firebaseReady;

  const meQuery = useMeQuery(isReady && hasCredential);

  // Start exactly one event poller per signed-in tab once /v1/me succeeds (W-E1).
  useEventPoller(Boolean(isReady && hasCredential && meQuery.data));

  const signInDev = useCallback(
    (uid: string, email: string, displayName?: string) => {
      const cleanUid = uid.trim();
      const cleanEmail = email.trim();
      const cleanName = displayName?.trim() ?? "";
      const token = cleanName
        ? `dev:${cleanUid}:${cleanEmail}:${cleanName}`
        : `dev:${cleanUid}:${cleanEmail}`;
      setDevToken(token);
      devTokenRef.current = token;
      setDevTokenState(token);
      queryClient.removeQueries({ queryKey: meKeys.all });
    },
    [queryClient],
  );

  const signInGoogle = useCallback(async () => {
    await signInWithGoogle();
  }, []);

  const signInEmailPassword = useCallback(
    async (email: string, password: string, createAccount = false) => {
      if (createAccount) {
        await signUpWithEmail(email, password);
      } else {
        await signInWithEmail(email, password);
      }
    },
    [],
  );

  const refetchMe = useCallback(() => {
    void meQuery.refetch();
  }, [meQuery]);

  const value = useMemo<AuthContextValue>(
    () => ({
      authMode,
      isReady,
      isSignedIn: hasCredential,
      me: meQuery.data ?? null,
      meLoading: hasCredential && meQuery.isLoading,
      meError: hasCredential ? meQuery.error : null,
      refetchMe,
      signInDev,
      signInGoogle,
      signInEmailPassword,
      signOut,
    }),
    [
      authMode,
      isReady,
      hasCredential,
      meQuery.data,
      meQuery.isLoading,
      meQuery.error,
      refetchMe,
      signInDev,
      signInGoogle,
      signInEmailPassword,
      signOut,
    ],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error("useAuth must be used inside AuthProvider");
  }
  return ctx;
}

export function useOptionalAuth(): AuthContextValue | null {
  return useContext(AuthContext);
}
