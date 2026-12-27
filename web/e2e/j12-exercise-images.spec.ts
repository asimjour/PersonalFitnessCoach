import { devices, expect, test, type Page } from "@playwright/test";
import { ADMIN_TOKEN, E2E_API_URL, apiJson, devToken, expectAccessible } from "./helpers";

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

const TINY_PNG_BYTES = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAEElEQVR4nGP4z8AARAwQCgAf7gP9i18U1AAAAABJRU5ErkJggg==",
  "base64",
);

test("J-12 & J-12b Exercise images in session/logger with credit lightbox, Credits page, and coach custom exercise image vs shared 403", async ({
  browser,
  browserName,
  request,
}) => {
  const s = `${browserName}-${Date.now()}`;
  const coachUid = `j12-sara-${s}`;
  const coachEmail = `j12-sara-${s}@example.com`;
  const coachName = `Sara ${s}`;
  const memberUid = `j12-amir-${s}`;
  const memberEmail = `j12-amir-${s}@example.com`;
  const memberName = `Amir ${s}`;

  const coachTok = devToken(coachUid, coachEmail, coachName);
  const memberTok = devToken(memberUid, memberEmail, memberName);

  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const coachMe = await apiJson<{ actor: { id: string } }>(request, "GET", "/v1/me", coachTok);
  await apiJson(request, "POST", `/v1/admin/actors/${coachMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });
  await apiJson(request, "PATCH", "/v1/coach/profile", coachTok, {
    accepting_clients: true,
    bio: "Strength coach",
  });

  // Link member to coach and create a session with Back Squat (wger image) and Farmer Carry (pictogram fallback).
  await apiJson(request, "GET", "/v1/me", memberTok);
  const link = await apiJson<{ id: string }>(request, "POST", "/v1/me/coach", memberTok, {
    coach_id: coachMe.actor.id,
  });

  const exPage = await apiJson<{ items: { id: string; name: string; image_url: string }[] }>(
    request,
    "GET",
    "/v1/exercises?limit=100",
    coachTok,
  );
  const backSquat = exPage.items.find((e) => e.name === "Back Squat");
  const farmerCarry = exPage.items.find((e) => e.name === "Farmer Carry");
  expect(backSquat?.image_url).toBe("/exercise-images/back-squat.jpg");
  expect(farmerCarry).toBeDefined();

  await apiJson(request, "POST", `/v1/links/${link.id}/sessions`, coachTok, {
    title: "Strength & Carries",
    exercises: [
      { exercise_id: backSquat!.id, target_sets: 2, target_reps: "5" },
      { exercise_id: farmerCarry!.id, target_sets: 2, target_reps: "30m" },
    ],
  });

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });

  try {
    const memberPage = await memberCtx.newPage();
    const coachPage = await coachCtx.newPage();

    // J-12: Member sees exercise images in Today -> Session -> Workout Logger and opens credit lightbox.
    await signInDevUI(memberPage, memberUid, memberEmail, memberName);
    await expect(memberPage).toHaveURL(/\/app$/);
    await expect(
      memberPage.getByRole("img", { name: "Back Squat exercise illustration" }),
    ).toBeVisible();
    await memberPage.getByRole("link", { name: "Open Strength & Carries" }).click();

    await expect(
      memberPage.getByRole("img", { name: "Back Squat exercise illustration" }),
    ).toBeVisible();
    await expect(
      memberPage.getByRole("img", { name: "Farmer Carry muscle group pictogram" }),
    ).toBeVisible();
    await expectAccessible(memberPage, "J-12 Member Session with exercise images");

    // Tap Back Squat thumbnail to open lightbox and verify credit line.
    await memberPage.getByRole("button", { name: "View Back Squat image" }).click();
    const dialog = memberPage.getByRole("dialog", { name: "Back Squat image preview" });
    await expect(dialog).toBeVisible();
    await expect(dialog).toContainText("Photo: Workout Guru, CC-BY-SA 4, via wger");
    await dialog.getByRole("button", { name: "Close" }).click();
    await expect(dialog).toBeHidden();

    // Open Workout Logger and verify larger exercise image + credit lightbox.
    await memberPage.getByRole("link", { name: "Start workout" }).click();
    await expect(
      memberPage.getByRole("img", { name: "Back Squat exercise illustration" }),
    ).toBeVisible();
    await memberPage.getByRole("button", { name: "View Back Squat image" }).click();
    await expect(
      memberPage.getByRole("dialog", { name: "Back Squat image preview" }),
    ).toContainText("via wger");
    await memberPage
      .getByRole("dialog", { name: "Back Squat image preview" })
      .getByRole("button", { name: "Close" })
      .click();
    await expectAccessible(memberPage, "J-12 Workout Logger with exercise images");

    // Member opens Credits page from Me.
    await memberPage.getByRole("link", { name: "Me" }).click();
    await memberPage.getByRole("link", { name: "View credits" }).click();
    await expect(memberPage).toHaveURL(/\/app\/credits$/);
    await expect(memberPage.getByRole("heading", { name: "Exercise image credits" })).toBeVisible();
    await expect(memberPage.getByText("Back Squat")).toBeVisible();
    await expectAccessible(memberPage, "J-12 Member Credits page");

    // J-12b: Coach adds an image to their own exercise and cannot change a shared one.
    await signInDevUI(coachPage, coachUid, coachEmail, coachName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    await coachPage.getByRole("link", { name: "Exercises" }).click();
    await expect(coachPage).toHaveURL(/\/coach\/exercises$/);

    const customName = `Coach Custom Press ${s}`;
    await coachPage.getByLabel("Exercise name").fill(customName);
    await coachPage.getByLabel("Muscle group").fill("shoulders");
    await coachPage.getByRole("button", { name: "Add exercise" }).click();
    await expect(coachPage.getByText(`Added "${customName}" to your library.`)).toBeVisible();

    const customRow = coachPage.locator("tr", { hasText: customName });
    await customRow.getByRole("button", { name: "Add image" }).click();
    await customRow.locator('input[type="file"]').setInputFiles({
      name: "custom-ex.png",
      mimeType: "image/png",
      buffer: TINY_PNG_BYTES,
    });
    await customRow.getByRole("button", { name: "Upload photo" }).click();
    await expect(coachPage.getByText(`Updated image for "${customName}".`)).toBeVisible();
    const customImgSrc =
      (await customRow
        .getByRole("img", { name: `${customName} exercise illustration` })
        .getAttribute("src")) ?? "";
    expect(customImgSrc).toContain("/dev-storage/images/");

    // Shared exercise row does NOT show an "Add image" button for coach, and API refuses PATCH with 403.
    const sharedRow = coachPage.locator("tr", { hasText: "Back Squat" }).first();
    await expect(sharedRow.getByRole("button", { name: "Add image" })).toHaveCount(0);

    const uploadedId = customImgSrc.split("/dev-storage/images/")[1]?.split(".jpg")[0] ?? "";
    expect(uploadedId.length).toBeGreaterThan(10);
    const forbidShared = await request.patch(`${E2E_API_URL}/v1/exercises/${backSquat!.id}`, {
      headers: { Authorization: `Bearer ${coachTok}` },
      data: { image_id: uploadedId },
    });
    expect(forbidShared.status()).toBe(403);

    // Coach opens Credits page from sidebar.
    await coachPage.getByRole("link", { name: "Credits" }).click();
    await expect(coachPage).toHaveURL(/\/coach\/credits$/);
    await expect(coachPage.getByRole("heading", { name: "Exercise image credits" })).toBeVisible();
    await expectAccessible(coachPage, "J-12b Coach Credits page");
  } finally {
    await Promise.all([memberCtx.close(), coachCtx.close()]);
  }
});
