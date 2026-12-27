import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components, operations } from "../schema.d.ts";
import { meKeys } from "./me";

export type CoachCard = components["schemas"]["CoachCard"];
export type CoachCardPage = components["schemas"]["CoachCardPage"];
export type CoachProfile = components["schemas"]["CoachProfile"];
export type CoachProfileDetail = components["schemas"]["CoachProfileDetail"];
export type PatchCoachProfileRequest = NonNullable<
  operations["patchCoachProfile"]["requestBody"]
>["content"]["application/json"];

export const coachesKeys = {
  all: ["coaches"] as const,
  detail: (coachId: string) => ["coaches", coachId] as const,
};

export function useCoachesQuery(enabled = true) {
  return useQuery({
    queryKey: coachesKeys.all,
    queryFn: async (): Promise<CoachCardPage> => {
      const result = await apiClient.GET("/v1/coaches", {
        params: { query: { limit: 100 } },
      });
      return unwrapApiResponse(result);
    },
    enabled,
  });
}

export function useCoachProfileQuery(coachId: string, enabled = true) {
  return useQuery({
    queryKey: coachesKeys.detail(coachId),
    queryFn: async (): Promise<CoachProfileDetail> => {
      const result = await apiClient.GET("/v1/coaches/{id}", {
        params: { path: { id: coachId } },
      });
      return unwrapApiResponse(result);
    },
    enabled: enabled && coachId.length > 0,
  });
}

export function useUpdateCoachProfileMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: PatchCoachProfileRequest): Promise<CoachProfile> => {
      const result = await apiClient.PATCH("/v1/coach/profile", { body });
      return unwrapApiResponse(result);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: meKeys.all });
      void queryClient.invalidateQueries({ queryKey: coachesKeys.all });
    },
  });
}
