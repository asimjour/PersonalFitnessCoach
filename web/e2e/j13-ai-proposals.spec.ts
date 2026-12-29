import { devices, expect, test, type Page } from "@playwright/test";
import { ADMIN_TOKEN, apiJson, devToken, expectAccessible } from "./helpers";

async function pollNow(page: Page) {
  await page.evaluate(async () => {
    await window.__spotterPollNow?.();
  });
}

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

test("J-13 & J-13b & J-13c AI session proposals: consent gating, instructions, propose, edit, add to queue, regenerate, discard, and 4th proposal refused", async ({
  browser,
  browserName,
  request,
}) => {
  const s = `${browserName}-${Date.now()}`;
  const coachUid = `j13-sara-${s}`;
  const coachEmail = `j13-sara-${s}@example.com`;
  const coachName = `Sara ${s}`;
  const memberUid = `j13-amir-${s}`;
  const memberEmail = `j13-amir-${s}@example.com`;
  const memberName = `Amir ${s}`;

  const coachTok = devToken(coachUid, coachEmail, coachName);
  const memberTok = devToken(memberUid, memberEmail, memberName);

  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const coachMe = await apiJson<{ actor: { id: string } }>(request, "GET", "/v1/me", coachTok);
  await apiJson(request, "POST", `/v1/admin/actors/${coachMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });
  await apiJson(request, "PATCH", "/v1/coach/profile", coachTok, {
    bio: "Strength & conditioning coach",
    accepting_clients: true,
  });

  // Link Amir -> Sara and complete profile (leaving ai_planning_consent null initially for J-13b).
  const link = await apiJson<{ id: string }>(request, "POST", "/v1/me/coach", memberTok, {
    coach_id: coachMe.actor.id,
  });
  await apiJson(request, "PATCH", `/v1/links/${link.id}/profile`, memberTok, {
    base_version: 0,
    about: "Runner building full-body strength",
    experience_level: "intermediate",
    training_focus: ["strength"],
    goals: "Stronger legs and upper body",
    injury_areas: ["knee_left"],
    injuries: "Avoid deep painful knee flexion",
    days_per_week: 3,
    session_minutes: 45,
    current_routine: "Runs 3x/week",
    equipment: "Full gym",
    schedule: "Mon/Wed/Fri mornings",
    preferences: "Compound lifts",
  });

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberPage = await memberCtx.newPage();
  const coachPage = await coachCtx.newPage();

  try {
    // --- J-13b: Member without consent ---
    // Coach opens client page and sees consent-required message + disabled Propose button.
    await signInDevUI(coachPage, coachUid, coachEmail, coachName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    await coachPage.goto(`/coach/clients/${link.id}`);
    await expect(
      coachPage.getByText(/This client hasn't allowed AI-assisted planning/i),
    ).toBeVisible();
    await expect(coachPage.getByRole("button", { name: "Propose a session" })).toBeDisabled();

    // Member signs in, sees consent card on Today (profile complete, consent null),
    // then goes to Me and turns AI-assisted planning ON.
    await signInDevUI(memberPage, memberUid, memberEmail, memberName);
    await expect(memberPage).toHaveURL(/\/app$/);
    await expect(
      memberPage.getByText(
        /Let your coach use AI \(Google Gemini\) to help draft your sessions from these answers\?/i,
      ),
    ).toBeVisible();
    await expectAccessible(memberPage, "J-13b Member Today AI consent card");

    await memberPage.getByRole("link", { name: "Me" }).click();
    const consentToggle = memberPage.getByLabel(
      /Let my coach use AI \(Google Gemini\) to help draft my sessions/i,
    );
    await expect(consentToggle).not.toBeChecked();
    await consentToggle.check();
    await expect(memberPage.getByText("AI-assisted planning allowed.")).toBeVisible();
    await expectAccessible(memberPage, "J-13b Member Me AI consent toggle");

    // --- J-13: Coach writes standing & client instructions, proposes, edits one exercise, adds to queue ---
    // 1. Standing AI instructions on Coach Profile (prefilled with default template).
    await coachPage.getByRole("link", { name: "Profile", exact: true }).click();
    await expect(coachPage).toHaveURL(/\/coach\/profile$/);
    const standingBox = coachPage.getByLabel("AI instructions", { exact: true });
    await expect(standingBox).not.toHaveValue("");
    await standingBox.fill("Favor compound lifts with clean warm-up progressions.");
    await coachPage.getByRole("button", { name: "Save profile" }).click();
    await expect(coachPage.getByText("Profile saved.")).toBeVisible();

    // 2. Client-specific AI instructions on client page.
    await coachPage.goto(`/coach/clients/${link.id}`);
    await expect(coachPage.getByRole("button", { name: "Propose a session" })).toBeEnabled();
    await coachPage
      .getByLabel("Client AI instructions", { exact: true })
      .fill("Keep left knee comfortable; cap sessions at 45 minutes.");
    await coachPage.getByRole("button", { name: "Save instructions" }).click();
    await expect(coachPage.getByText("Client AI instructions saved.")).toBeVisible();
    await expect(coachPage.getByText(new RegExp(`Last updated by ${coachName}`))).toBeVisible();

    // 3. Propose a session with a note.
    await coachPage.getByRole("button", { name: "Propose a session" }).click();
    await coachPage
      .getByLabel("Optional note for this proposal")
      .fill("Upper body focus, 45 minutes");
    await coachPage.getByRole("button", { name: "Generate proposal" }).click();

    await expect(coachPage.getByRole("heading", { name: "Proposals (1)" })).toBeVisible();
    const firstCard = coachPage.locator('[data-testid^="proposal-card-"]').first();
    await expect(firstCard.getByText("AI", { exact: true })).toBeVisible();
    await expect(firstCard.getByText("Rationale (coach only)")).toBeVisible();
    await expectAccessible(coachPage, "J-13 Coach Queue with AI proposal");

    // Expand "View what was sent": includes instructions & note, never member name or email.
    await firstCard.getByText("View what was sent").click();
    await expect(firstCard).toContainText("Favor compound lifts");
    await expect(firstCard).toContainText("Keep left knee comfortable");
    await expect(firstCard).toContainText("Upper body focus, 45 minutes");
    await expect(firstCard).not.toContainText(memberName);
    await expect(firstCard).not.toContainText(memberEmail);

    // Member does NOT see the proposal before Add to queue.
    await memberPage.getByRole("link", { name: "Today" }).click();
    await pollNow(memberPage);
    await expect(memberPage.getByText("Your coach is preparing your sessions")).toBeVisible();

    // 4. Coach edits the proposal (SessionEditor with W8 ClientBriefSidePanel) and saves.
    await firstCard.getByRole("button", { name: /^Edit proposal / }).click();
    await expect(coachPage.getByTestId("session-editor-injuries")).toContainText("Left knee");
    await coachPage.getByLabel("Session title").fill("Edited AI Upper Focus");
    await coachPage.getByRole("button", { name: "Add exercise" }).click();
    await coachPage.getByRole("button", { name: "Save proposal" }).click();

    await expect(coachPage.getByText("Edited AI Upper Focus")).toBeVisible();
    await expect(firstCard.getByText("Edited", { exact: true })).toBeVisible();

    // Still invisible to member until added to queue.
    await pollNow(memberPage);
    await expect(memberPage.getByText("Edited AI Upper Focus")).toHaveCount(0);

    // 5. Add proposal to queue -> member now sees it with exact R-P3 provenance label,
    // and accepted session no longer shows "View what was sent" (R-AI7).
    await coachPage.getByRole("button", { name: "Add to queue: Edited AI Upper Focus" }).click();
    await expect(coachPage.getByRole("heading", { name: "Proposals (0)" })).toBeVisible();
    await expect(coachPage.getByRole("heading", { name: "Session queue (1)" })).toBeVisible();
    await expect(coachPage.getByText("View what was sent")).toHaveCount(0);

    await pollNow(memberPage);
    await expect(memberPage.getByText("Edited AI Upper Focus")).toBeVisible();
    await expect(
      memberPage.getByText(`Drafted by AI, edited and approved by ${coachName}`),
    ).toBeVisible();
    await expectAccessible(memberPage, "J-13 Member Today with accepted AI session");

    // --- J-13c: Regenerate, Discard, and 4th open proposal refused (409) ---
    for (let i = 1; i <= 3; i++) {
      await coachPage.getByRole("button", { name: "Propose a session" }).click();
      await coachPage.getByLabel("Optional note for this proposal").fill(`Proposal ${i}`);
      await coachPage.getByRole("button", { name: "Generate proposal" }).click();
      await expect(coachPage.getByRole("heading", { name: `Proposals (${i})` })).toBeVisible();
    }

    // Attempting a 4th open proposal returns 409 conflict and displays server error.
    await coachPage.getByRole("button", { name: "Propose a session" }).click();
    await coachPage.getByLabel("Optional note for this proposal").fill("Fourth proposal");
    await coachPage.getByRole("button", { name: "Generate proposal" }).click();
    await expect(coachPage.getByText(/Could not generate proposal/i)).toBeVisible();
    await expect(coachPage.getByText(/max 3/i)).toBeVisible();
    await coachPage.getByRole("button", { name: "Cancel", exact: true }).click();

    // Regenerate first proposal with a note.
    const regenTarget = coachPage.locator('[data-testid^="proposal-card-"]').first();
    await regenTarget.getByRole("button", { name: /^Regenerate / }).click();
    await regenTarget
      .getByLabel("Note for regenerated proposal (optional)")
      .fill("Fresh conditioning focus");
    await regenTarget.getByRole("button", { name: "Confirm regenerate" }).click();
    await expect(coachPage.getByText("Proposal regenerated.")).toBeVisible();

    // Discard one proposal -> count drops from 3 to 2.
    await coachPage
      .locator('[data-testid^="proposal-card-"]')
      .first()
      .getByRole("button", { name: /^Discard / })
      .click();
    await expect(coachPage.getByRole("heading", { name: "Proposals (2)" })).toBeVisible();
  } finally {
    await Promise.all([memberCtx.close(), coachCtx.close()]);
  }
});
