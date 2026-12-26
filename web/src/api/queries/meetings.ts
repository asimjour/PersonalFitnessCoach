import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type Meeting = components["schemas"]["Meeting"];
export type MeetingPage = components["schemas"]["MeetingPage"];
export type RequestMeetingRequest = components["schemas"]["RequestMeetingRequest"];
export type UpdateMeetingRequest = components["schemas"]["UpdateMeetingRequest"];

export function useMeetingsQuery(linkId: string | undefined) {
  return useQuery({
    queryKey: ["links", linkId, "meetings"],
    enabled: Boolean(linkId),
    queryFn: async () =>
      unwrapApiResponse(
        await apiClient.GET("/v1/links/{link_id}/meetings", {
          params: {
            path: { link_id: linkId! },
            query: { limit: 50 },
          },
        }),
      ),
  });
}

export function useRequestMeetingMutation(linkId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: RequestMeetingRequest) =>
      unwrapApiResponse(
        await apiClient.POST("/v1/links/{link_id}/meetings", {
          params: { path: { link_id: linkId } },
          body,
        }),
      ),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["links", linkId, "meetings"] }),
        queryClient.invalidateQueries({ queryKey: ["links", linkId, "messages"] }),
        queryClient.invalidateQueries({ queryKey: ["escalations"] }),
        queryClient.invalidateQueries({ queryKey: ["briefing"] }),
      ]);
    },
  });
}

export function useUpdateMeetingMutation(linkId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ meetingId, body }: { meetingId: string; body: UpdateMeetingRequest }) =>
      unwrapApiResponse(
        await apiClient.PATCH("/v1/meetings/{id}", {
          params: { path: { id: meetingId } },
          body,
        }),
      ),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["links", linkId, "meetings"] }),
        queryClient.invalidateQueries({ queryKey: ["links", linkId, "messages"] }),
        queryClient.invalidateQueries({ queryKey: ["briefing"] }),
      ]);
    },
  });
}
