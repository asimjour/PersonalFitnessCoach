import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { ADMIN_TOKEN, apiJson, devToken, expectAccessible } from "./helpers";

async function signInDevUI(page: Page, uid: string, email: string, name: string) {
  await page.goto("/signin");
  await page.getByLabel("Dev UID").fill(uid);
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Display name (optional)").fill(name);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
}

async function expectNoHorizontalScroll(page: Page, screenName: string) {
  const dims = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }));
  expect(
    dims.scrollWidth,
    `Horizontal overflow on ${screenName}: scrollWidth=${dims.scrollWidth} > clientWidth=${dims.clientWidth}`,
  ).toBeLessThanOrEqual(dims.clientWidth);
}

async function setupPair(request: APIRequestContext, tag: string) {
  const saraUid = `${tag}-sara`;
  const saraEmail = `${tag}-sara@example.com`;
  const saraName = `Sara ${tag}`;
  const amirUid = `${tag}-amir`;
  const amirEmail = `${tag}-amir@example.com`;
  const amirName = `Amir ${tag}`;

  const saraTok = devToken(saraUid, saraEmail, saraName);
  const amirTok = devToken(amirUid, amirEmail, amirName);

  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const saraMe = await apiJson<{ actor: { id: string } }>(request, "GET", "/v1/me", saraTok);
  await apiJson(request, "POST", `/v1/admin/actors/${saraMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });
  await apiJson(request, "GET", "/v1/me", amirTok);
  const link = await apiJson<{ id: string }>(request, "POST", "/v1/me/coach", amirTok, {
    coach_id: saraMe.actor.id,
  });

  return { saraUid, saraEmail, saraName, amirUid, amirEmail, amirName, linkId: link.id };
}

test("W6 Polish: 360px member screens have zero horizontal scroll, valid web manifest without service worker, and accessible keyboard coach desk", async ({
  browser,
  request,
  browserName,
}) => {
  const tag = `w6-${browserName}-${Date.now()}`;
  const { saraUid, saraEmail, saraName, amirUid, amirEmail, amirName, linkId } = await setupPair(
    request,
    tag,
  );

  // 1. Check manifest.webmanifest & icons (W6: Add to Home Screen, NO service worker).
  const manifestRes = await request.get("/manifest.webmanifest");
  expect(manifestRes.ok()).toBe(true);
  const manifest = (await manifestRes.json()) as {
    name: string;
    short_name: string;
    display: string;
    icons: Array<{ src: string; sizes: string }>;
  };
  expect(manifest.name).toBe("Spotter 24/7");
  expect(manifest.display).toBe("standalone");
  expect(manifest.icons.length).toBeGreaterThanOrEqual(2);
  for (const icon of manifest.icons) {
    const iconRes = await request.get(icon.src);
    expect(iconRes.ok(), `Manifest icon ${icon.src} failed`).toBe(true);
  }

  // 2. Member screens at strict 360px phone viewport: zero horizontal scroll + axe clean + no SW registered.
  const memberCtx = await browser.newContext({ viewport: { width: 360, height: 740 } });
  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberPage = await memberCtx.newPage();
  const coachPage = await coachCtx.newPage();

  try {
    await signInDevUI(memberPage, amirUid, amirEmail, amirName);
    await expect(memberPage).toHaveURL(/\/app$/);

    const swCount = await memberPage.evaluate(async () => {
      if (!("serviceWorker" in navigator)) {
        return 0;
      }
      const regs = await navigator.serviceWorker.getRegistrations();
      return regs.length;
    });
    expect(swCount).toBe(0);

    const memberRoutes = [
      "/app",
      "/app/history",
      "/app/progress",
      "/app/videos",
      "/app/videos/new",
      "/app/chat",
      "/app/me",
    ];
    for (const route of memberRoutes) {
      await memberPage.goto(route);
      await expect(memberPage.locator('main:not([aria-busy="true"])')).toBeVisible();
      await expect(memberPage.locator('[aria-busy="true"]')).toHaveCount(0);
      await expectNoHorizontalScroll(memberPage, `360px ${route}`);
      await expectAccessible(memberPage, `W6 360px ${route}`);
    }

    // 3. Coach screens at 1280x800: keyboard Tab navigation + axe clean across all sidebar screens.
    await signInDevUI(coachPage, saraUid, saraEmail, saraName);
    await expect(coachPage).toHaveURL(/\/coach$/);

    const coachRoutes = [
      "/coach",
      "/coach/clients",
      `/coach/clients/${linkId}`,
      "/coach/videos",
      "/coach/drafts",
      "/coach/escalations",
      "/coach/exercises",
      "/coach/profile",
      "/coach/invitations",
    ];
    for (const route of coachRoutes) {
      await coachPage.goto(route);
      await expect(coachPage.locator('main:not([aria-busy="true"])')).toBeVisible();
      await expect(coachPage.locator('[aria-busy="true"]')).toHaveCount(0);
      await coachPage.keyboard.press("Tab");
      const focusedTag = await coachPage.evaluate(() => document.activeElement?.tagName ?? "");
      expect(["A", "BUTTON", "INPUT", "SELECT", "TEXTAREA"]).toContain(focusedTag);
      await expectAccessible(coachPage, `W6 coach ${route}`);
    }
  } finally {
    await Promise.all([memberCtx.close(), coachCtx.close()]);
  }
});
