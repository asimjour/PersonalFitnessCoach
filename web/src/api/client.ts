import createClient from "openapi-fetch";
import type { components, paths } from "./schema.d.ts";

export type ErrorBody = components["schemas"]["ErrorBody"];
export type ErrorResponse = components["schemas"]["ErrorResponse"];

export interface ApiAuthBridge {
  getToken: (forceRefresh?: boolean) => Promise<string | null>;
  onUnauthorized: () => Promise<void> | void;
}

let authBridge: ApiAuthBridge | null = null;

export function configureApiAuth(bridge: ApiAuthBridge | null): void {
  authBridge = bridge;
}

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly serverMessage: string;
  readonly userMessage: string;
  readonly requestId?: string;
  readonly canReload: boolean;
  readonly canRetry: boolean;

  constructor(params: {
    status: number;
    code: string;
    serverMessage: string;
    userMessage: string;
    requestId?: string;
  }) {
    super(params.userMessage);
    this.name = "ApiError";
    this.status = params.status;
    this.code = params.code;
    this.serverMessage = params.serverMessage;
    this.userMessage = params.userMessage;
    this.requestId = params.requestId;
    this.canReload = params.status === 409;
    this.canRetry = params.status === 0 || params.status === 429 || params.status >= 500;
  }
}

/** Map an HTTP status + ErrorResponse body into a typed ApiError (W-ER1). */
export function mapApiError(
  status: number,
  body?: Partial<ErrorResponse> | null,
  fallbackRequestId?: string | null,
): ApiError {
  const errBody = body?.error;
  const code = errBody?.code ?? (status === 0 ? "network_error" : "internal");
  const serverMessage = errBody?.message ?? "";
  const requestId = errBody?.request_id || fallbackRequestId || undefined;

  let userMessage: string;
  if (status === 0) {
    userMessage = "Could not reach the server. Check your connection and try again.";
  } else if (status === 400) {
    userMessage = serverMessage || "Please check your input and try again.";
  } else if (status === 401) {
    userMessage = "Your session has expired. Please sign in again.";
  } else if (status === 403 || status === 404) {
    userMessage = "Not available";
  } else if (status === 409) {
    userMessage = serverMessage || "This item changed elsewhere. Reload to see the latest version.";
  } else if (status === 410) {
    userMessage = "This link has expired";
  } else if (status === 413) {
    userMessage = serverMessage || "That file is too large.";
  } else if (status === 429) {
    userMessage = "Too many requests. Please wait a moment and try again.";
  } else if (status >= 500) {
    userMessage = "Something went wrong on the server. Please try again.";
  } else {
    userMessage = serverMessage || "Request failed. Please try again.";
  }

  return new ApiError({
    status,
    code,
    serverMessage,
    userMessage,
    requestId,
  });
}

export function toNetworkError(cause: unknown): ApiError {
  const msg = cause instanceof Error ? cause.message : "Network error";
  return new ApiError({
    status: 0,
    code: "network_error",
    serverMessage: msg,
    userMessage: "Could not reach the server. Check your connection and try again.",
  });
}

async function fetchWithAuth(input: Request): Promise<Response> {
  const sendWithToken = async (req: Request, token: string | null): Promise<Response> => {
    const cloned = req.clone();
    if (token) {
      cloned.headers.set("Authorization", `Bearer ${token}`);
    }
    return globalThis.fetch(cloned);
  };

  const initialToken = authBridge ? await authBridge.getToken(false) : null;
  let response: Response;
  try {
    response = await sendWithToken(input, initialToken);
  } catch (err) {
    throw toNetworkError(err);
  }

  // W-A1: on 401, refresh token once and retry; if still 401, sign out.
  if (response.status === 401 && authBridge) {
    const refreshedToken = await authBridge.getToken(true);
    if (refreshedToken && refreshedToken !== initialToken) {
      try {
        response = await sendWithToken(input, refreshedToken);
      } catch (err) {
        throw toNetworkError(err);
      }
    }
    if (response.status === 401) {
      await authBridge.onUnauthorized();
    }
  }

  return response;
}

const defaultBaseUrl =
  typeof window !== "undefined" && window.location?.origin && window.location.origin !== "null"
    ? window.location.origin
    : "";

export const apiClient = createClient<paths>({
  baseUrl: defaultBaseUrl,
  fetch: fetchWithAuth,
});

export function unwrapApiResponse<T>(result: { data?: T; error?: unknown; response: Response }): T {
  if (result.data !== undefined && result.response.ok) {
    return result.data;
  }
  const requestId = result.response.headers.get("X-Request-Id");
  throw mapApiError(
    result.response.status,
    result.error as Partial<ErrorResponse> | undefined,
    requestId,
  );
}
