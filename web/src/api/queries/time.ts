import { useQuery } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type TimeResponse = components["schemas"]["TimeResponse"];

export const timeKeys = {
  now: ["server-time"] as const,
};

export async function fetchServerTime(): Promise<TimeResponse> {
  const result = await apiClient.GET("/v1/time");
  return unwrapApiResponse(result);
}

export function useServerTimeQuery(enabled = true) {
  return useQuery({
    queryKey: timeKeys.now,
    queryFn: fetchServerTime,
    enabled,
    staleTime: 0,
  });
}
