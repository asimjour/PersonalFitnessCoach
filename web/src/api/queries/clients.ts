import { useQuery } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type ClientSummary = components["schemas"]["ClientSummary"];
export type ClientSummaryPage = components["schemas"]["ClientSummaryPage"];

export const clientsKeys = {
  all: ["clients"] as const,
};

export function useClientsQuery() {
  return useQuery({
    queryKey: clientsKeys.all,
    queryFn: async (): Promise<ClientSummaryPage> => {
      const result = await apiClient.GET("/v1/clients", {
        params: { query: { limit: 100 } },
      });
      return unwrapApiResponse(result);
    },
  });
}
