import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";
import { clientsKeys } from "./clients";

export type ProfileVersion = components["schemas"]["ProfileVersion"];
export type ProfileVersionPage = components["schemas"]["ProfileVersionPage"];
export type PatchProfileRequest = components["schemas"]["PatchProfileRequest"];
export type ProfileOptionsResponse = components["schemas"]["ProfileOptionsResponse"];
export type LabeledOption = components["schemas"]["LabeledOption"];

export const profileKeys = {
  options: ["profile", "options"] as const,
  latest: (linkId: string) => ["links", linkId, "profile"] as const,
  versions: (linkId: string) => ["links", linkId, "profile", "versions"] as const,
};

export function useProfileOptionsQuery(enabled = true) {
  return useQuery({
    queryKey: profileKeys.options,
    queryFn: async (): Promise<ProfileOptionsResponse> => {
      const result = await apiClient.GET("/v1/profile/options");
      return unwrapApiResponse(result);
    },
    staleTime: 5 * 60_000,
    enabled,
  });
}

export function useLinkProfileQuery(linkId: string, enabled = true) {
  return useQuery({
    queryKey: profileKeys.latest(linkId),
    queryFn: async (): Promise<ProfileVersion> => {
      const result = await apiClient.GET("/v1/links/{link_id}/profile", {
        params: { path: { link_id: linkId } },
      });
      return unwrapApiResponse(result);
    },
    enabled: enabled && linkId.length > 0,
  });
}

export function useLinkProfileVersionsQuery(linkId: string, enabled = true) {
  return useQuery({
    queryKey: profileKeys.versions(linkId),
    queryFn: async (): Promise<ProfileVersionPage> => {
      const result = await apiClient.GET("/v1/links/{link_id}/profile/versions", {
        params: { path: { link_id: linkId }, query: { limit: 50 } },
      });
      return unwrapApiResponse(result);
    },
    enabled: enabled && linkId.length > 0,
  });
}

export function usePatchLinkProfileMutation(linkId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: PatchProfileRequest) => {
      const result = await apiClient.PATCH("/v1/links/{link_id}/profile", {
        params: { path: { link_id: linkId } },
        body,
      });
      return unwrapApiResponse(result);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: profileKeys.latest(linkId) });
      void qc.invalidateQueries({ queryKey: profileKeys.versions(linkId) });
      void qc.invalidateQueries({ queryKey: clientsKeys.all });
    },
  });
}
