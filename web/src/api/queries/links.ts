import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type Link = components["schemas"]["Link"];
export type LinkAIInstructions = components["schemas"]["LinkAIInstructions"];

export const linksKeys = {
  detail: (linkId: string) => ["links", linkId] as const,
  aiInstructions: (linkId: string) => ["links", linkId, "ai-instructions"] as const,
};

export function useLinkQuery(linkId: string, enabled = true) {
  return useQuery({
    queryKey: linksKeys.detail(linkId),
    queryFn: async (): Promise<Link> => {
      const result = await apiClient.GET("/v1/links/{link_id}", {
        params: { path: { link_id: linkId } },
      });
      return unwrapApiResponse(result);
    },
    enabled: enabled && linkId.length > 0,
  });
}

export function useLinkAIInstructionsQuery(linkId: string, enabled = true) {
  return useQuery({
    queryKey: linksKeys.aiInstructions(linkId),
    queryFn: async (): Promise<LinkAIInstructions> => {
      const result = await apiClient.GET("/v1/links/{link_id}/ai-instructions", {
        params: { path: { link_id: linkId } },
      });
      return unwrapApiResponse(result);
    },
    enabled: enabled && linkId.length > 0,
  });
}

export function useUpdateLinkAIInstructionsMutation(linkId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (text: string): Promise<LinkAIInstructions> => {
      const result = await apiClient.PUT("/v1/links/{link_id}/ai-instructions", {
        params: { path: { link_id: linkId } },
        body: { text },
      });
      return unwrapApiResponse(result);
    },
    onSuccess: (data) => {
      qc.setQueryData(linksKeys.aiInstructions(linkId), data);
      void qc.invalidateQueries({ queryKey: linksKeys.aiInstructions(linkId) });
    },
  });
}
