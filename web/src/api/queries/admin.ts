import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, mapApiError, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type AdminActor = components["schemas"]["AdminActor"];
export type APIKeySummary = components["schemas"]["APIKeySummary"];
export type CreatedAgentResponse = components["schemas"]["CreatedAgentResponse"];
export type CreatedAPIKey = components["schemas"]["CreatedAPIKey"];
export type ActorListPage = components["schemas"]["ActorListPage"];

export const adminKeys = {
  all: ["admin"] as const,
  actors: (filters?: { role?: string; kind?: string }) =>
    ["admin", "actors", filters?.role ?? "", filters?.kind ?? ""] as const,
};

export function useAdminActorsQuery(filters?: { role?: string; kind?: string }) {
  return useQuery({
    queryKey: adminKeys.actors(filters),
    queryFn: async (): Promise<ActorListPage> => {
      const query: { limit: number; role?: string; kind?: string } = { limit: 200 };
      if (filters?.role) {
        query.role = filters.role;
      }
      if (filters?.kind) {
        query.kind = filters.kind;
      }
      return unwrapApiResponse(
        await apiClient.GET("/v1/admin/actors", {
          params: { query },
        }),
      );
    },
  });
}

export function useSetActorRoleMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { actorId: string; role: "client" | "coach" | "admin" }) =>
      unwrapApiResponse(
        await apiClient.POST("/v1/admin/actors/{id}/role", {
          params: { path: { id: input.actorId } },
          body: { role: input.role },
        }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminKeys.all });
    },
  });
}

export function useCreateAgentMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: {
      display_name: string;
      role: "coach" | "none";
      bio?: string;
      specialties?: string[];
    }): Promise<CreatedAgentResponse> =>
      unwrapApiResponse(
        await apiClient.POST("/v1/admin/agents", {
          body: input,
        }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminKeys.all });
    },
  });
}

export function useIssueKeyMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { agentId: string; label?: string }): Promise<CreatedAPIKey> =>
      unwrapApiResponse(
        await apiClient.POST("/v1/admin/agents/{id}/keys", {
          params: { path: { id: input.agentId } },
          body: input.label ? { label: input.label } : {},
        }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminKeys.all });
    },
  });
}

export function useRevokeKeyMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (keyId: string) => {
      const res = await apiClient.DELETE("/v1/admin/keys/{key_id}", {
        params: { path: { key_id: keyId } },
      });
      if (!res.response.ok) {
        throw mapApiError(
          res.response.status,
          res.error as Parameters<typeof mapApiError>[1],
          res.response.headers.get("X-Request-Id"),
        );
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminKeys.all });
    },
  });
}

export function useSetSupervisorMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { coachId: string; supervisorId: string }) =>
      unwrapApiResponse(
        await apiClient.PUT("/v1/admin/coaches/{id}/supervisor", {
          params: { path: { id: input.coachId } },
          body: { supervisor_id: input.supervisorId },
        }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminKeys.all });
    },
  });
}

export function useLinkAssistantMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { assistantId: string; coachId: string }) =>
      unwrapApiResponse(
        await apiClient.POST("/v1/admin/assistants", {
          body: { assistant_id: input.assistantId, coach_id: input.coachId },
        }),
      ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminKeys.all });
    },
  });
}

export function useUnlinkAssistantMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { assistantId: string; coachId: string }) => {
      const res = await apiClient.DELETE("/v1/admin/assistants/{assistant_id}/{coach_id}", {
        params: { path: { assistant_id: input.assistantId, coach_id: input.coachId } },
      });
      if (!res.response.ok) {
        throw mapApiError(
          res.response.status,
          res.error as Parameters<typeof mapApiError>[1],
          res.response.headers.get("X-Request-Id"),
        );
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminKeys.all });
    },
  });
}
