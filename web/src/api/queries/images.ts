import { useMutation, useQueryClient } from "@tanstack/react-query";
import { apiClient, unwrapApiResponse } from "../client";
import type { components } from "../schema.d.ts";
import { newClientId } from "../../lib/ids";
import { adminKeys } from "./admin";
import { clientsKeys } from "./clients";
import { coachesKeys } from "./coaches";
import { meKeys } from "./me";

export type ImageView = components["schemas"]["ImageView"];
export type CreateImageRequest = components["schemas"]["CreateImageRequest"];

const ALLOWED_IMAGE_TYPES = new Set(["image/jpeg", "image/png", "image/webp"]);
export const MAX_IMAGE_BYTES = 10 * 1024 * 1024;

export function resolveImageContentType(
  file: File,
): "image/jpeg" | "image/png" | "image/webp" | null {
  const ct = file.type.toLowerCase().trim();
  if (ALLOWED_IMAGE_TYPES.has(ct)) {
    return ct as "image/jpeg" | "image/png" | "image/webp";
  }
  const lower = file.name.toLowerCase();
  if (lower.endsWith(".jpg") || lower.endsWith(".jpeg")) {
    return "image/jpeg";
  }
  if (lower.endsWith(".png")) {
    return "image/png";
  }
  if (lower.endsWith(".webp")) {
    return "image/webp";
  }
  return null;
}

/**
 * Runs the full W9 image upload pipeline:
 * POST /v1/images -> single PUT to signed upload URL -> POST /v1/images/{id}/complete.
 */
export async function uploadAndCompleteImage(
  file: Blob,
  contentType: "image/jpeg" | "image/png" | "image/webp",
  purpose: "actor_photo" | "exercise_image",
): Promise<ImageView> {
  if (file.size <= 0 || file.size > MAX_IMAGE_BYTES) {
    throw new Error("Image must be between 1 byte and 10 MB.");
  }
  const id = newClientId();
  const created = unwrapApiResponse(
    await apiClient.POST("/v1/images", {
      body: {
        id,
        purpose,
        content_type: contentType,
        size_bytes: file.size,
      },
    }),
  );

  const putRes = await globalThis.fetch(created.upload.url, {
    method: created.upload.method,
    headers: created.upload.headers,
    body: file,
  });
  if (!putRes.ok) {
    throw new Error(`Upload failed with HTTP ${putRes.status}.`);
  }

  return unwrapApiResponse(
    await apiClient.POST("/v1/images/{id}/complete", {
      params: { path: { id } },
    }),
  );
}

export function usePutMyPhotoMutation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (imageId: string) =>
      unwrapApiResponse(
        await apiClient.PUT("/v1/me/photo", {
          body: { image_id: imageId },
        }),
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: meKeys.all });
      void qc.invalidateQueries({ queryKey: coachesKeys.all });
      void qc.invalidateQueries({ queryKey: clientsKeys.all });
    },
  });
}

export function useDeleteMyPhotoMutation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async () => unwrapApiResponse(await apiClient.DELETE("/v1/me/photo")),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: meKeys.all });
      void qc.invalidateQueries({ queryKey: coachesKeys.all });
      void qc.invalidateQueries({ queryKey: clientsKeys.all });
    },
  });
}

export function useAdminSetActorPhotoMutation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (input: { actorId: string; imageId: string }) =>
      unwrapApiResponse(
        await apiClient.PUT("/v1/admin/actors/{id}/photo", {
          params: { path: { id: input.actorId } },
          body: { image_id: input.imageId },
        }),
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.all });
      void qc.invalidateQueries({ queryKey: coachesKeys.all });
    },
  });
}
