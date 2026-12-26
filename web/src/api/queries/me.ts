import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components, operations } from "../schema.d.ts";

export type MeResponse = components["schemas"]["MeResponse"];
export type Actor = components["schemas"]["Actor"];
export type UpdateMeRequest = NonNullable<
  operations["patchMe"]["requestBody"]
>["content"]["application/json"];
export type PickCoachRequest = NonNullable<
  operations["postMeCoach"]["requestBody"]
>["content"]["application/json"];
export type Link = components["schemas"]["Link"];

export const meKeys = {
  all: ["me"] as const,
};

export async function fetchMe(): Promise<MeResponse> {
  const result = await apiClient.GET("/v1/me");
  return unwrapApiResponse(result);
}

export function useMeQuery(enabled: boolean) {
  return useQuery({
    queryKey: meKeys.all,
    queryFn: fetchMe,
    enabled,
    retry: (failureCount, error) => {
      if (error && typeof error === "object" && "status" in error) {
        const status = (error as { status: number }).status;
        if (status >= 400 && status < 500) {
          return false;
        }
      }
      return failureCount < 1;
    },
  });
}

export function useUpdateMeMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: UpdateMeRequest): Promise<MeResponse> => {
      const result = await apiClient.PATCH("/v1/me", { body });
      return unwrapApiResponse(result);
    },
    onSuccess: (data) => {
      queryClient.setQueryData(meKeys.all, data);
      void queryClient.invalidateQueries({ queryKey: meKeys.all });
    },
  });
}

export function usePickCoachMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: PickCoachRequest): Promise<Link> => {
      const result = await apiClient.POST("/v1/me/coach", { body });
      return unwrapApiResponse(result);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: meKeys.all });
      void queryClient.invalidateQueries({ queryKey: ["coaches"] });
      void queryClient.invalidateQueries({ queryKey: ["clients"] });
    },
  });
}
