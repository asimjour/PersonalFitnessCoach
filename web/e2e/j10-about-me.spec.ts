import { devices, expect, test, type Page } from "@playwright/test";
import { ADMIN_TOKEN, apiJson, devToken, expectAccessible } from "./helpers";

function phoneOptionsFor(browserName: string) {
  return browserName === "webkit" ? devices["iPhone 14"] : devices["Pixel 7"];
}

async function signInDevUI(page: Page, uid: string, email: string, name: string) {
  await page.goto("/signin");
  await page.getByLabel("Dev UID").fill(uid);
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Display name (optional)").fill(name);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
}

test("J-10 & J-10b & J-10c Guided About me flow, resume at step 4, coach brief + session editor panel, and API validation", async ({
  browser,
  browserName,
  request,
}) => {
  const s = `${browserName}-${Date.now()}`;
  const coachUid = `j10-sara-${s}`;
  const coachEmail = `j10-sara-${s}@example.com`;
  const coachName = `Sara ${s}`;
  const memberUid = `j10-amir-${s}`;
  const memberEmail = `j10-amir-${s}@example.com`;
  const memberName = `Amir ${s}`;

  const coachTok = devToken(coachUid, coachEmail, coachName);
  const memberTok = devToken(memberUid, memberEmail, memberName);

  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const coachMe = await apiJson<{ actor: { id: string } }>(request, "GET", "/v1/me", coachTok);
  await apiJson(request, "POST", `/v1/admin/actors/${coachMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });
  await apiJson(request, "PATCH", "/v1/coach/profile", coachTok, {
    bio: "Strength & mobility coach",
    accepting_clients: true,
  });

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberPage = await memberCtx.newPage();
  const coachPage = await coachCtx.newPage();

  try {
    // 1. Member signs in and picks coach -> automatically lands on guided About you flow (step 1).
    await signInDevUI(memberPage, memberUid, memberEmail, memberName);
    await expect(memberPage).toHaveURL(/\/app$/);
    await memberPage.getByRole("button", { name: `Pick ${coachName}` }).click();
    await expect(memberPage).toHaveURL(/\/app\/about-me/);
    await expect(memberPage.getByText(/Your coach will see these answers/i)).toBeVisible();
    await expectAccessible(memberPage, "J-10 About me step 1");

    // Complete steps 1, 2, 3.
    await memberPage
      .getByLabel("Tell us about yourself")
      .fill("Desk worker training for strength.");
    await memberPage.getByRole("button", { name: "Next" }).click();

    await expect(memberPage.getByRole("heading", { name: "Experience level" })).toBeVisible();
    await memberPage.getByRole("radio", { name: "Intermediate" }).click();
    await memberPage.getByRole("button", { name: "Next" }).click();

    await expect(memberPage.getByRole("heading", { name: "Training focus" })).toBeVisible();
    await memberPage.getByRole("button", { name: "Strength" }).click();
    await memberPage.getByRole("button", { name: "Mobility" }).click();
    await memberPage.getByRole("button", { name: "Next" }).click();

    // 2. Leave at step 4 (Goals) -> Today shows "Finish your profile (3 of 8)".
    await expect(memberPage.getByRole("heading", { name: "Goals" })).toBeVisible();
    await memberPage.getByRole("button", { name: "Later" }).click();
    await expect(memberPage).toHaveURL(/\/app$/);
    await expect(memberPage.getByText("Finish your profile (3 of 8)")).toBeVisible();

    // J-10b partial check: Coach Clients list marks member as "Profile incomplete".
    await signInDevUI(coachPage, coachUid, coachEmail, coachName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    await coachPage.getByRole("link", { name: "Clients", exact: true }).click();
    const amirRow = coachPage.locator("tr", { hasText: memberName });
    await expect(amirRow).toBeVisible();
    await expect(amirRow.getByText("Profile incomplete")).toBeVisible();

    // 3. Member resumes from Today -> lands directly on step 4 (Goals) and finishes steps 4-8.
    await memberPage.getByRole("link", { name: "Continue" }).click();
    await expect(memberPage).toHaveURL(/\/app\/about-me/);
    await expect(memberPage.getByRole("heading", { name: "Goals" })).toBeVisible();
    await memberPage.getByLabel("What are your main goals?").fill("Squat 120 kg pain-free");
    await memberPage.getByRole("button", { name: "Next" }).click();

    await expect(memberPage.getByRole("heading", { name: "Injuries & limitations" })).toBeVisible();
    await memberPage.getByRole("button", { name: "Left knee" }).click();
    await memberPage.getByLabel("Injury details (optional)").fill("Mild soreness on deep flexion");
    await memberPage.getByRole("button", { name: "Next" }).click();

    await expect(memberPage.getByRole("heading", { name: "Current routine" })).toBeVisible();
    await memberPage.getByLabel("Days per week (0–7)").fill("3");
    await memberPage.getByLabel("Session length in minutes (10–240)").fill("50");
    await memberPage.getByLabel("What do you do right now?").fill("Light dumbbell workouts");
    await memberPage.getByRole("button", { name: "Next" }).click();

    await expect(memberPage.getByRole("heading", { name: "Equipment" })).toBeVisible();
    await memberPage
      .getByLabel("What equipment do you have access to?")
      .fill("Full commercial gym");
    await memberPage.getByRole("button", { name: "Next" }).click();

    await expect(memberPage.getByRole("heading", { name: "Schedule & preferences" })).toBeVisible();
    await memberPage.getByLabel("Preferred training schedule").fill("Mon/Wed/Fri 7am");
    await memberPage.getByLabel("Training preferences").fill("Prefer compound lifts");
    await memberPage.getByRole("button", { name: "Finish" }).click();

    await expect(
      memberPage.getByText(/Let your coach use AI \(Google Gemini\) to help draft your sessions/i),
    ).toBeVisible();
    await memberPage.getByRole("button", { name: "Yes" }).click();

    await expect(memberPage).toHaveURL(/\/app$/);
    await expect(memberPage.getByText(/Finish your profile/)).toHaveCount(0);

    // 4. Member reopens a step later from Me ("Edit my profile") and updates Equipment.
    await memberPage.getByRole("link", { name: "Me" }).click();
    await expect(memberPage.getByRole("link", { name: "Edit my profile" })).toBeVisible();
    await memberPage.getByRole("link", { name: "Equipment" }).click();
    await expect(memberPage.getByRole("heading", { name: "Equipment" })).toBeVisible();
    await memberPage
      .getByLabel("What equipment do you have access to?")
      .fill("Home squat rack + barbell");
    await memberPage.getByRole("button", { name: "Next" }).click();
    await memberPage.getByRole("button", { name: "Later" }).click();

    // 5. J-10b: Coach sees Client brief on Profile tab, then opens Session editor with collapsible brief side panel and writes a session.
    await coachPage.reload();
    await expect(amirRow.getByText("Profile incomplete")).toHaveCount(0);
    await amirRow.getByRole("link", { name: memberName }).click();
    await coachPage.getByRole("button", { name: "Profile" }).click();
    await expect(coachPage.getByRole("heading", { name: "Client brief" })).toBeVisible();
    await expect(coachPage.getByText("Home squat rack + barbell")).toBeVisible();
    await expect(coachPage.getByText("Left knee")).toBeVisible();
    await expectAccessible(coachPage, "J-10b Coach Profile brief");

    await coachPage.getByRole("button", { name: "Queue" }).click();
    await coachPage.getByRole("button", { name: "New session" }).click();
    const injuriesBox = coachPage.getByTestId("session-editor-injuries");
    await expect(injuriesBox).toContainText("Left knee");
    await coachPage.getByRole("button", { name: "Hide brief" }).click();
    await expect(injuriesBox).toContainText("Left knee");
    await coachPage.getByRole("button", { name: "Show brief" }).click();

    await coachPage.getByLabel("Session title").fill("Knee-Friendly Lower A");
    await coachPage.getByRole("button", { name: "Add exercise" }).click();
    await coachPage.getByRole("button", { name: "Create session" }).click();
    await expect(coachPage.getByText("Knee-Friendly Lower A")).toBeVisible();
    await expectAccessible(coachPage, "J-10b Coach Queue after session from brief");

    // 6. J-10c: Member cannot write summary (403) and invalid option values return 400.
    const memberMe = await apiJson<{ link: { id: string } }>(request, "GET", "/v1/me", memberTok);
    const prof = await apiJson<{ version: number }>(
      request,
      "GET",
      `/v1/links/${memberMe.link.id}/profile`,
      memberTok,
    );
    const summaryRes = await request.patch(`/v1/links/${memberMe.link.id}/profile`, {
      headers: { Authorization: `Bearer ${memberTok}` },
      data: { base_version: prof.version, summary: "forbidden" },
    });
    expect(summaryRes.status()).toBe(403);

    const invalidOptRes = await request.patch(`/v1/links/${memberMe.link.id}/profile`, {
      headers: { Authorization: `Bearer ${memberTok}` },
      data: { base_version: prof.version, experience_level: "grandmaster" },
    });
    expect(invalidOptRes.status()).toBe(400);
  } finally {
    await Promise.all([memberCtx.close(), coachCtx.close()]);
  }
});
