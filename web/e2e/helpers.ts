import AxeBuilder from "@axe-core/playwright";
import { expect, type APIRequestContext, type Page } from "@playwright/test";

export const E2E_API_URL = process.env.E2E_API_URL ?? "http://127.0.0.1:18080";
export const ADMIN_TOKEN = "dev:e2e-admin:admin@example.com:Admin";

export function devToken(uid: string, email: string, name?: string): string {
  return name ? `dev:${uid}:${email}:${name}` : `dev:${uid}:${email}`;
}

export async function apiJson<T>(
  request: APIRequestContext,
  method: "GET" | "POST" | "PATCH" | "PUT" | "DELETE",
  path: string,
  token: string,
  data?: unknown,
): Promise<T> {
  const res = await request.fetch(`${E2E_API_URL}${path}`, {
    method,
    headers: {
      Authorization: `Bearer ${token}`,
      ...(data !== undefined ? { "Content-Type": "application/json" } : {}),
    },
    data: data !== undefined ? JSON.stringify(data) : undefined,
  });
  const text = await res.text();
  if (!res.ok()) {
    throw new Error(`${method} ${path} failed (${res.status()}): ${text}`);
  }
  return (text ? JSON.parse(text) : undefined) as T;
}

/**
 * Run @axe-core/playwright on the current screen and fail on serious or critical issues (WT-4).
 */
export async function expectAccessible(page: Page, screenName: string): Promise<void> {
  const results = await new AxeBuilder({ page }).analyze();
  const severe = results.violations.filter(
    (v) => v.impact === "serious" || v.impact === "critical",
  );
  expect(
    severe,
    `Accessibility violations on ${screenName}: ${JSON.stringify(severe, null, 2)}`,
  ).toEqual([]);
}
