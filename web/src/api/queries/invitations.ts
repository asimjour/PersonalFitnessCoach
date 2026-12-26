import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";
import { meKeys } from "./me";

export type Invitation = components["schemas"]["Invitation"];
export type InvitationPage = components["schemas"]["InvitationPage"];
export type InvitationDetail = components["schemas"]["InvitationDetail"];
export type Link = components["schemas"]["Link"];

export const invitationsKeys = {
  all: ["invitations"] as const,
  detail: (token: string) => ["invitations", "detail", token] as const,
};

export function useInvitationsQuery() {
  return useQuery({
    queryKey: invitationsKeys.all,
    queryFn: async (): Promise<InvitationPage> => {
      const result = await apiClient.GET("/v1/invitations", {
        params: { query: { limit: 100 } },
      });
      return unwrapApiResponse(result);
    },
  });
}

export function useCreateInvitationMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (): Promise<Invitation> => {
      const result = await apiClient.POST("/v1/invitations");
      return unwrapApiResponse(result);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: invitationsKeys.all });
    },
  });
}

export function useInvitationDetailQuery(token: string, enabled: boolean) {
  return useQuery({
    queryKey: invitationsKeys.detail(token),
    queryFn: async (): Promise<InvitationDetail> => {
      const result = await apiClient.GET("/v1/invitations/{token}", {
        params: { path: { token } },
      });
      return unwrapApiResponse(result);
    },
    enabled: enabled && token.length > 0,
    retry: false,
  });
}

export function useAcceptInvitationMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (token: string): Promise<Link> => {
      const result = await apiClient.POST("/v1/invitations/{token}/accept", {
        params: { path: { token } },
      });
      return unwrapApiResponse(result);
    },
    onSuccess: (_, token) => {
      void queryClient.invalidateQueries({ queryKey: meKeys.all });
      void queryClient.invalidateQueries({ queryKey: invitationsKeys.detail(token) });
      void queryClient.invalidateQueries({ queryKey: ["clients"] });
    },
  });
}
