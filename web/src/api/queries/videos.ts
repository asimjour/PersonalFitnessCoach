import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";

export type Video = components["schemas"]["Video"];
export type VideoThread = components["schemas"]["VideoThread"];
export type VideoComment = components["schemas"]["VideoComment"];
export type CreateVideoRequest = components["schemas"]["CreateVideoRequest"];
export type CreateVideoThreadRequest = components["schemas"]["CreateVideoThreadRequest"];
export type PostVideoCommentRequest = components["schemas"]["PostVideoCommentRequest"];
export type SignedDownload = components["schemas"]["SignedDownload"];
export type ThreadStatus = "open" | "answered" | "closed";

export const DOWNLOAD_URL_REFRESH_MS = 12 * 60 * 1000; // 12 minutes (W-V4)

export function useLinkVideoThreadsQuery(linkId: string | undefined, status?: ThreadStatus) {
  return useQuery({
    queryKey: ["links", linkId, "video-threads", status ?? "all"],
    enabled: Boolean(linkId),
    queryFn: async () =>
      unwrapApiResponse(
        await apiClient.GET("/v1/links/{link_id}/video-threads", {
          params: {
            path: { link_id: linkId! },
            query: status ? { status } : {},
          },
        }),
      ),
  });
}

export function useAllVideoThreadsQuery(status?: ThreadStatus) {
  return useQuery({
    queryKey: ["video-threads", "all", status ?? "all"],
    queryFn: async () =>
      unwrapApiResponse(
        await apiClient.GET("/v1/video-threads", {
          params: {
            query: status ? { status } : {},
          },
        }),
      ),
  });
}

export function useVideoThreadQuery(threadId: string | undefined) {
  return useQuery({
    queryKey: ["video-threads", threadId],
    enabled: Boolean(threadId),
    queryFn: async () =>
      unwrapApiResponse(
        await apiClient.GET("/v1/video-threads/{id}", {
          params: { path: { id: threadId! } },
        }),
      ),
  });
}

export function useVideoDownloadQuery(videoId: string | undefined, enabled: boolean) {
  return useQuery({
    queryKey: ["videos", videoId, "download"],
    enabled: Boolean(videoId) && enabled,
    staleTime: DOWNLOAD_URL_REFRESH_MS,
    gcTime: 14 * 60 * 1000,
    refetchInterval: DOWNLOAD_URL_REFRESH_MS,
    queryFn: async () =>
      unwrapApiResponse(
        await apiClient.GET("/v1/videos/{id}/download", {
          params: { path: { id: videoId! } },
        }),
      ),
  });
}

export function useCreateVideoMutation() {
  return useMutation({
    mutationFn: async (body: CreateVideoRequest) =>
      unwrapApiResponse(await apiClient.POST("/v1/videos", { body })),
  });
}

export function useCompleteVideoMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (videoId: string) =>
      unwrapApiResponse(
        await apiClient.POST("/v1/videos/{id}/complete", {
          params: { path: { id: videoId } },
        }),
      ),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["video-threads"] });
      await queryClient.invalidateQueries({ queryKey: ["links"] });
    },
  });
}

export function useCreateVideoThreadMutation(linkId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: CreateVideoThreadRequest) =>
      unwrapApiResponse(
        await apiClient.POST("/v1/links/{link_id}/video-threads", {
          params: { path: { link_id: linkId } },
          body,
        }),
      ),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["links", linkId, "video-threads"] }),
        queryClient.invalidateQueries({ queryKey: ["links", linkId, "messages"] }),
        queryClient.invalidateQueries({ queryKey: ["video-threads"] }),
        queryClient.invalidateQueries({ queryKey: ["briefing"] }),
      ]);
    },
  });
}

export function usePostVideoCommentMutation(threadId: string, linkId?: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: PostVideoCommentRequest) =>
      unwrapApiResponse(
        await apiClient.POST("/v1/video-threads/{id}/comments", {
          params: { path: { id: threadId } },
          body,
        }),
      ),
    onSuccess: async () => {
      const ops = [
        queryClient.invalidateQueries({ queryKey: ["video-threads", threadId] }),
        queryClient.invalidateQueries({ queryKey: ["video-threads", "all"] }),
        queryClient.invalidateQueries({ queryKey: ["briefing"] }),
      ];
      if (linkId) {
        ops.push(queryClient.invalidateQueries({ queryKey: ["links", linkId, "video-threads"] }));
      }
      await Promise.all(ops);
    },
  });
}

export function useCloseVideoThreadMutation(threadId: string, linkId?: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () =>
      unwrapApiResponse(
        await apiClient.POST("/v1/video-threads/{id}/close", {
          params: { path: { id: threadId } },
        }),
      ),
    onSuccess: async () => {
      const ops = [
        queryClient.invalidateQueries({ queryKey: ["video-threads", threadId] }),
        queryClient.invalidateQueries({ queryKey: ["video-threads", "all"] }),
        queryClient.invalidateQueries({ queryKey: ["briefing"] }),
      ];
      if (linkId) {
        ops.push(queryClient.invalidateQueries({ queryKey: ["links", linkId, "video-threads"] }));
      }
      await Promise.all(ops);
    },
  });
}
