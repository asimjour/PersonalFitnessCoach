import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components, operations } from "../schema.d.ts";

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
