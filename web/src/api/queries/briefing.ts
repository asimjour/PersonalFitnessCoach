import { useQuery } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type Briefing = components["schemas"]["Briefing"];
export type BriefingItem = components["schemas"]["BriefingItem"];

export function useBriefingQuery(since?: string) {
  return useQuery({
    queryKey: ["briefing", since ?? "default"],
    queryFn: async () =>
      unwrapApiResponse(
        await apiClient.GET("/v1/coach/briefing", {
          params: {
            query: since ? { since } : {},
          },
        }),
      ),
  });
}
