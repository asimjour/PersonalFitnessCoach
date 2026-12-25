import { devices, expect, test } from "@playwright/test";
import { ADMIN_TOKEN, apiJson, devToken, expectAccessible } from "./helpers";

test("J-0 dev client sees member shell, promoted coach sees coach shell, signed-out /app redirects to sign-in", async ({
  browser,
  browserName,
  request,
}) => {
  const suffix = `${browserName}-${Date.now()}`;
  const memberUid = `j0-member-${suffix}`;
  const memberEmail = `j0-member-${suffix}@example.com`;
  const coachUid = `j0-coach-${suffix}`;
  const coachEmail = `j0-coach-${suffix}@example.com`;

  // Setup through the API: sign in admin and promote the coach actor.
  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const coachMe = await apiJson<{ actor: { id: string; role: string } }>(
    request,
    "GET",
    "/v1/me",
    devToken(coachUid, coachEmail, "Coach Sara"),
  );
  await apiJson(request, "POST", `/v1/admin/actors/${coachMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });

  // Member context at phone viewport (Pixel 7 on Chromium, iPhone 14 on WebKit, WT-1).
  const phoneDevice = browserName === "webkit" ? devices["iPhone 14"] : devices["Pixel 7"];
  const { defaultBrowserType: _unused, ...phoneContextOptions } = phoneDevice;
  const memberContext = await browser.newContext(phoneContextOptions);
  const memberPage = await memberContext.newPage();

  // Coach context at laptop 1280x800 viewport (WT-1).
  const coachContext = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const coachPage = await coachContext.newPage();

  try {
    // 1. Signed-out visit to /app redirects to /signin.
    await memberPage.goto("/app");
    await expect(memberPage).toHaveURL(/\/signin$/);
    await expect(
      memberPage.getByRole("heading", { name: "Sign in to Spotter 24/7" }),
    ).toBeVisible();
    await expectAccessible(memberPage, "Sign-in screen (phone)");

    // 2. Dev user signs in as a client and sees the member shell (5 bottom tabs).
    await memberPage.getByLabel("Dev UID").fill(memberUid);
    await memberPage.getByLabel("Email").fill(memberEmail);
    await memberPage.getByLabel("Display name (optional)").fill("Amir");
    await memberPage.getByRole("button", { name: "Sign in", exact: true }).click();

    await expect(memberPage).toHaveURL(/\/app$/);
    const memberNav = memberPage.getByRole("navigation", { name: "Member navigation" });
    await expect(memberNav).toBeVisible();
    for (const tab of ["Today", "History", "Videos", "Chat", "Me"]) {
      await expect(memberNav.getByRole("link", { name: tab })).toBeVisible();
    }
    await expectAccessible(memberPage, "Member shell Today (phone)");

    // Test hook for event poller (WT-2) is exposed in test mode and runs cleanly.
    const pollResult = await memberPage.evaluate(async () => {
      if (typeof window.__spotterPollNow !== "function") {
        return -1;
      }
      return window.__spotterPollNow();
    });
    expect(pollResult).toBeGreaterThanOrEqual(0);

    // Wrong-role route redirects client from /coach back to /app (W-A4).
    await memberPage.goto("/coach");
    await expect(memberPage).toHaveURL(/\/app$/);

    // 3. In the second context, the admin-promoted coach signs in and sees the coach shell.
    await coachPage.goto("/signin");
    await coachPage.getByLabel("Dev UID").fill(coachUid);
    await coachPage.getByLabel("Email").fill(coachEmail);
    await coachPage.getByLabel("Display name (optional)").fill("Coach Sara");
    await coachPage.getByRole("button", { name: "Sign in", exact: true }).click();

    await expect(coachPage).toHaveURL(/\/coach$/);
    const coachNav = coachPage.getByRole("navigation", { name: "Coach navigation" });
    await expect(coachNav).toBeVisible();
    for (const item of [
      "Today",
      "Clients",
      "Videos",
      "Drafts",
      "Escalations",
      "Exercises",
      "Profile",
      "Invitations",
    ]) {
      await expect(coachNav.getByRole("link", { name: item })).toBeVisible();
    }
    await expectAccessible(coachPage, "Coach shell Today (1280x800)");

    // Wrong-role route redirects coach from /app back to /coach (W-A4).
    await coachPage.goto("/app");
    await expect(coachPage).toHaveURL(/\/coach$/);
  } finally {
    await memberContext.close();
    await coachContext.close();
  }
});
