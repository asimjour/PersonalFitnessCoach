import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type Message = components["schemas"]["Message"];
export type MessagePage = components["schemas"]["MessagePage"];
export type PostMessageRequest = components["schemas"]["PostMessageRequest"];

export function useMessagesQuery(linkId: string | undefined) {
  return useQuery({
    queryKey: ["links", linkId, "messages"],
    enabled: Boolean(linkId),
    queryFn: async () =>
      unwrapApiResponse(
        await apiClient.GET("/v1/links/{link_id}/messages", {
          params: {
            path: { link_id: linkId! },
            query: { limit: 100 },
          },
        }),
      ),
  });
}

export function usePostMessageMutation(linkId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: PostMessageRequest) =>
      unwrapApiResponse(
        await apiClient.POST("/v1/links/{link_id}/messages", {
          params: { path: { link_id: linkId } },
          body,
        }),
      ),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["links", linkId, "messages"] }),
        queryClient.invalidateQueries({ queryKey: ["briefing"] }),
      ]);
    },
  });
}
