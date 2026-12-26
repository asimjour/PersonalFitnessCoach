import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type Draft = components["schemas"]["Draft"];
export type DraftPage = components["schemas"]["DraftPage"];
export type DraftStatus = "pending" | "approved" | "rejected" | "superseded";

export function useDraftsQuery(status?: DraftStatus, linkId?: string) {
  return useQuery({
    queryKey: ["drafts", status ?? "all", linkId ?? "all"],
    queryFn: async () =>
      unwrapApiResponse(
        await apiClient.GET("/v1/drafts", {
          params: {
            query: {
              ...(status ? { status } : {}),
              ...(linkId ? { link_id: linkId } : {}),
              limit: 100,
            },
          },
        }),
      ),
  });
}

export function useApproveDraftMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({
      draftId,
      payload,
    }: {
      draftId: string;
      payload?: Record<string, unknown>;
    }) =>
      unwrapApiResponse(
        await apiClient.POST("/v1/drafts/{id}/approve", {
          params: { path: { id: draftId } },
          body: payload ? { payload: payload as Record<string, never> } : {},
        }),
      ),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["drafts"] }),
        queryClient.invalidateQueries({ queryKey: ["briefing"] }),
        queryClient.invalidateQueries({ queryKey: ["links"] }),
        queryClient.invalidateQueries({ queryKey: ["video-threads"] }),
        queryClient.invalidateQueries({ queryKey: ["clients"] }),
      ]);
    },
  });
}

export function useRejectDraftMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ draftId, reason }: { draftId: string; reason?: string }) =>
      unwrapApiResponse(
        await apiClient.POST("/v1/drafts/{id}/reject", {
          params: { path: { id: draftId } },
          body: reason ? { reason } : {},
        }),
      ),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["drafts"] }),
        queryClient.invalidateQueries({ queryKey: ["briefing"] }),
      ]);
    },
  });
}
