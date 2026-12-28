import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";
import { timeKeys } from "./time";

export type Session = components["schemas"]["Session"];
export type PlanExercise = components["schemas"]["PlanExercise"];
export type PlanExerciseInput = components["schemas"]["PlanExerciseInput"];
export type MySessionsResponse = components["schemas"]["MySessionsResponse"];
export type SessionList = components["schemas"]["SessionList"];
export type CreateSessionRequest = components["schemas"]["CreateSessionRequest"];
export type UpdateSessionRequest = components["schemas"]["UpdateSessionRequest"];
export type LogSessionRequest = components["schemas"]["LogSessionRequest"];
export type SessionLog = components["schemas"]["SessionLog"];
export type CheckInRequest = components["schemas"]["CheckInRequest"];
export type CheckIn = components["schemas"]["CheckIn"];

export type SessionStatusFilter = "queued" | "completed" | "skipped" | "proposed";

export const sessionsKeys = {
  mine: ["me", "sessions"] as const,
  byLink: (linkId: string, status?: SessionStatusFilter) =>
    status
      ? (["links", linkId, "sessions", status] as const)
      : (["links", linkId, "sessions"] as const),
  detail: (sessionId: string) => ["sessions", sessionId] as const,
};

export function useMySessionsQuery(enabled = true) {
  return useQuery({
    queryKey: sessionsKeys.mine,
    queryFn: async (): Promise<MySessionsResponse> => {
      const result = await apiClient.GET("/v1/me/sessions");
      return unwrapApiResponse(result);
    },
    enabled,
  });
}

export function useLinkSessionsQuery(
  linkId: string,
  status: SessionStatusFilter = "queued",
  enabled = true,
) {
  return useQuery({
    queryKey: sessionsKeys.byLink(linkId, status),
    queryFn: async (): Promise<SessionList> => {
      const result = await apiClient.GET("/v1/links/{link_id}/sessions", {
        params: { path: { link_id: linkId }, query: { status } },
      });
      return unwrapApiResponse(result);
    },
    enabled: enabled && linkId.length > 0,
  });
}

export function useSessionQuery(sessionId: string, enabled = true) {
  return useQuery({
    queryKey: sessionsKeys.detail(sessionId),
    queryFn: async (): Promise<Session> => {
      const result = await apiClient.GET("/v1/sessions/{id}", {
        params: { path: { id: sessionId } },
      });
      return unwrapApiResponse(result);
    },
    enabled: enabled && sessionId.length > 0,
    retry: (count, error) => {
      if (error && typeof error === "object" && "status" in error) {
        const st = (error as { status: number }).status;
        if (st >= 400 && st < 500) {
          return false;
        }
      }
      return count < 1;
    },
  });
}

export function useCreateSessionMutation(linkId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: CreateSessionRequest) => {
      const result = await apiClient.POST("/v1/links/{link_id}/sessions", {
        params: { path: { link_id: linkId } },
        body,
      });
      return unwrapApiResponse(result);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["links", linkId, "sessions"] });
      void qc.invalidateQueries({ queryKey: sessionsKeys.mine });
      void qc.invalidateQueries({ queryKey: ["clients"] });
    },
  });
}

export function useUpdateSessionMutation(linkId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ sessionId, body }: { sessionId: string; body: UpdateSessionRequest }) => {
      const result = await apiClient.PATCH("/v1/sessions/{id}", {
        params: { path: { id: sessionId } },
        body,
      });
      return unwrapApiResponse(result);
    },
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: ["links", linkId, "sessions"] });
      void qc.invalidateQueries({ queryKey: sessionsKeys.detail(vars.sessionId) });
      void qc.invalidateQueries({ queryKey: sessionsKeys.mine });
    },
  });
}

export function useDeleteSessionMutation(linkId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (sessionId: string): Promise<void> => {
      const result = await apiClient.DELETE("/v1/sessions/{id}", {
        params: { path: { id: sessionId } },
      });
      if (!result.response.ok) {
        unwrapApiResponse(result);
      }
    },
    onSuccess: (_, sessionId) => {
      void qc.invalidateQueries({ queryKey: ["links", linkId, "sessions"] });
      void qc.invalidateQueries({ queryKey: sessionsKeys.detail(sessionId) });
      void qc.invalidateQueries({ queryKey: sessionsKeys.mine });
      void qc.invalidateQueries({ queryKey: ["clients"] });
    },
  });
}

export function useReorderSessionsMutation(linkId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (sessionIds: string[]): Promise<SessionList> => {
      const result = await apiClient.PUT("/v1/links/{link_id}/sessions/order", {
        params: { path: { link_id: linkId } },
        body: { session_ids: sessionIds },
      });
      return unwrapApiResponse(result);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["links", linkId, "sessions"] });
      void qc.invalidateQueries({ queryKey: sessionsKeys.mine });
    },
  });
}

export function useCopySessionMutation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      sessionId,
      targetLinkId,
    }: {
      sessionId: string;
      targetLinkId: string;
    }) => {
      const result = await apiClient.POST("/v1/sessions/{id}/copy", {
        params: { path: { id: sessionId } },
        body: { link_id: targetLinkId },
      });
      return unwrapApiResponse(result);
    },
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: ["links", vars.targetLinkId, "sessions"] });
      void qc.invalidateQueries({ queryKey: ["clients"] });
    },
  });
}

export function useProposeSessionMutation(linkId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (note?: string): Promise<Session> => {
      const result = await apiClient.POST("/v1/links/{link_id}/session-proposals", {
        params: { path: { link_id: linkId } },
        body: note?.trim() ? { note: note.trim() } : {},
      });
      return unwrapApiResponse(result);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["links", linkId, "sessions"] });
    },
  });
}

export function useRegenerateProposalMutation(linkId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      sessionId,
      note,
    }: {
      sessionId: string;
      note?: string;
    }): Promise<Session> => {
      const result = await apiClient.POST("/v1/sessions/{id}/regenerate", {
        params: { path: { id: sessionId } },
        body: note?.trim() ? { note: note.trim() } : {},
      });
      return unwrapApiResponse(result);
    },
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: ["links", linkId, "sessions"] });
      void qc.invalidateQueries({ queryKey: sessionsKeys.detail(vars.sessionId) });
    },
  });
}

export function useAcceptProposalMutation(linkId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      sessionId,
      position,
    }: {
      sessionId: string;
      position?: number;
    }): Promise<Session> => {
      const result = await apiClient.POST("/v1/sessions/{id}/accept", {
        params: { path: { id: sessionId } },
        body: position !== undefined ? { position } : {},
      });
      return unwrapApiResponse(result);
    },
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: ["links", linkId, "sessions"] });
      void qc.invalidateQueries({ queryKey: sessionsKeys.detail(vars.sessionId) });
      void qc.invalidateQueries({ queryKey: sessionsKeys.mine });
      void qc.invalidateQueries({ queryKey: ["clients"] });
      void qc.invalidateQueries({ queryKey: ["briefing"] });
    },
  });
}

export function useLogSessionMutation(linkId?: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      sessionId,
      body,
    }: {
      sessionId: string;
      body: LogSessionRequest;
    }): Promise<SessionLog> => {
      const result = await apiClient.POST("/v1/sessions/{id}/log", {
        params: { path: { id: sessionId } },
        body,
      });
      return unwrapApiResponse(result);
    },
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: sessionsKeys.mine });
      void qc.invalidateQueries({ queryKey: sessionsKeys.detail(vars.sessionId) });
      void qc.invalidateQueries({ queryKey: timeKeys.now });
      if (linkId) {
        void qc.invalidateQueries({ queryKey: ["links", linkId, "sessions"] });
        void qc.invalidateQueries({ queryKey: ["links", linkId, "history"] });
        void qc.invalidateQueries({ queryKey: ["links", linkId, "progress"] });
      }
    },
  });
}

export function useSkipSessionMutation(linkId?: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      sessionId,
      reason,
    }: {
      sessionId: string;
      reason?: string;
    }): Promise<Session> => {
      const result = await apiClient.POST("/v1/sessions/{id}/skip", {
        params: { path: { id: sessionId } },
        body: reason?.trim() ? { reason: reason.trim() } : {},
      });
      return unwrapApiResponse(result);
    },
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: sessionsKeys.mine });
      void qc.invalidateQueries({ queryKey: sessionsKeys.detail(vars.sessionId) });
      void qc.invalidateQueries({ queryKey: timeKeys.now });
      if (linkId) {
        void qc.invalidateQueries({ queryKey: ["links", linkId, "sessions"] });
        void qc.invalidateQueries({ queryKey: ["links", linkId, "history"] });
      }
    },
  });
}

export function useSubmitCheckInMutation(linkId?: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      sessionLogId,
      body,
    }: {
      sessionLogId: string;
      body: CheckInRequest;
    }): Promise<CheckIn> => {
      const result = await apiClient.POST("/v1/session-logs/{id}/check-in", {
        params: { path: { id: sessionLogId } },
        body,
      });
      return unwrapApiResponse(result);
    },
    onSuccess: () => {
      if (linkId) {
        void qc.invalidateQueries({ queryKey: ["links", linkId, "history"] });
      }
      void qc.invalidateQueries({ queryKey: ["clients"] });
      void qc.invalidateQueries({ queryKey: ["escalations"] });
      void qc.invalidateQueries({ queryKey: ["briefing"] });
    },
  });
}
