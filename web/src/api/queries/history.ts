import { useQuery } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type HistoryEntry = components["schemas"]["HistoryEntry"];
export type HistoryPage = components["schemas"]["HistoryPage"];
export type ProgressReport = components["schemas"]["ProgressReport"];

export const historyKeys = {
  byLink: (linkId: string) => ["links", linkId, "history"] as const,
  progress: (linkId: string, exerciseId: string) =>
    ["links", linkId, "progress", exerciseId] as const,
};

export function useLinkHistoryQuery(linkId: string, enabled = true) {
  return useQuery({
    queryKey: historyKeys.byLink(linkId),
    queryFn: async (): Promise<HistoryPage> => {
      const result = await apiClient.GET("/v1/links/{link_id}/history", {
        params: { path: { link_id: linkId }, query: { limit: 100 } },
      });
      return unwrapApiResponse(result);
    },
    enabled: enabled && linkId.length > 0,
  });
}

export function useLinkProgressQuery(linkId: string, exerciseId: string, enabled = true) {
  return useQuery({
    queryKey: historyKeys.progress(linkId, exerciseId),
    queryFn: async (): Promise<ProgressReport> => {
      const result = await apiClient.GET("/v1/links/{link_id}/progress", {
        params: { path: { link_id: linkId }, query: { exercise_id: exerciseId } },
      });
      return unwrapApiResponse(result);
    },
    enabled: enabled && linkId.length > 0 && exerciseId.length > 0,
  });
}
