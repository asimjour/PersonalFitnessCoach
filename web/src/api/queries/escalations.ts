import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type Escalation = components["schemas"]["Escalation"];
export type EscalationPage = components["schemas"]["EscalationPage"];
export type EscalationStatus = "open" | "acknowledged" | "resolved";
export type UpdateEscalationRequest = components["schemas"]["UpdateEscalationRequest"];

export function useEscalationsQuery(status?: EscalationStatus, linkId?: string) {
  return useQuery({
    queryKey: ["escalations", status ?? "all", linkId ?? "all"],
    queryFn: async () =>
      unwrapApiResponse(
        await apiClient.GET("/v1/escalations", {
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

export function useUpdateEscalationMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({
      escalationId,
      body,
    }: {
      escalationId: string;
      body: UpdateEscalationRequest;
    }) =>
      unwrapApiResponse(
        await apiClient.PATCH("/v1/escalations/{id}", {
          params: { path: { id: escalationId } },
          body,
        }),
      ),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["escalations"] }),
        queryClient.invalidateQueries({ queryKey: ["briefing"] }),
      ]);
    },
  });
}
