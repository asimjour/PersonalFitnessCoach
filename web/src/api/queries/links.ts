import { useQuery } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type Link = components["schemas"]["Link"];

export const linksKeys = {
  detail: (linkId: string) => ["links", linkId] as const,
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
