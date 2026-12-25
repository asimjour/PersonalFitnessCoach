import { useQuery } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type MeResponse = components["schemas"]["MeResponse"];
export type Actor = components["schemas"]["Actor"];

export const meKeys = {
  all: ["me"] as const,
};

export async function fetchMe(): Promise<MeResponse> {
  const result = await apiClient.GET("/v1/me");
  return unwrapApiResponse(result);
}

export function useMeQuery(enabled: boolean) {
  return useQuery({
    queryKey: meKeys.all,
    queryFn: fetchMe,
    enabled,
    retry: (failureCount, error) => {
      if (error && typeof error === "object" && "status" in error) {
        const status = (error as { status: number }).status;
        if (status >= 400 && status < 500) {
          return false;
        }
      }
      return failureCount < 1;
    },
  });
}
