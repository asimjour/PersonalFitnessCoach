import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components, operations } from "../schema.d.ts";
import { sessionsKeys } from "./sessions";

export type Exercise = components["schemas"]["Exercise"];
export type ExercisePage = components["schemas"]["ExercisePage"];
export type CreateExerciseRequest = NonNullable<
  operations["createExercise"]["requestBody"]
>["content"]["application/json"];

export const exercisesKeys = {
  all: ["exercises"] as const,
  search: (q: string) => ["exercises", q] as const,
};

export function useExercisesQuery(q = "") {
  return useQuery({
    queryKey: exercisesKeys.search(q),
    queryFn: async (): Promise<ExercisePage> => {
      const result = await apiClient.GET("/v1/exercises", {
        params: { query: q.trim() ? { q: q.trim(), limit: 100 } : { limit: 100 } },
      });
      return unwrapApiResponse(result);
    },
  });
}

export function useCreateExerciseMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: CreateExerciseRequest): Promise<Exercise> => {
      const result = await apiClient.POST("/v1/exercises", { body });
      return unwrapApiResponse(result);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: exercisesKeys.all });
    },
  });
}

export function usePatchExerciseImageMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({
      exerciseId,
      imageId,
    }: {
      exerciseId: string;
      imageId: string;
    }): Promise<Exercise> => {
      const result = await apiClient.PATCH("/v1/exercises/{id}", {
        params: { path: { id: exerciseId } },
        body: { image_id: imageId },
      });
      return unwrapApiResponse(result);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: exercisesKeys.all });
      void queryClient.invalidateQueries({ queryKey: sessionsKeys.mine });
      void queryClient.invalidateQueries({ queryKey: ["links"] });
      void queryClient.invalidateQueries({ queryKey: ["sessions"] });
    },
  });
}
