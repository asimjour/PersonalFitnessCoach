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

// Minimal valid 2x2 PNG (base64) for browser upload tests.
const TINY_PNG_BYTES = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAIAAAD91JpzAAAAEElEQVR4nGP4z8AARAwQCgAf7gP9i18U1AAAAABJRU5ErkJggg==",
  "base64",
);

// Minimal valid JPEG with an embedded APP1 EXIF segment containing fake GPS coordinates.
function makeJpegWithExif(): Buffer {
  // Valid 1x1 JPEG bytes (SOI + APP0 + DQT + SOF0 + DHT + SOS + data + EOI)
  const baseJpeg = Buffer.from(
    "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAgGBgcGBQgHBwcJCQgKDBQNDAsLDBkSEw8UHRofHh0aHBwgJC4nICIsIxwcKDcpLDAxNDQ0Hyc5PTgyPC4zNDL/wAALCAABAAEBAREA/8QAFAABAAAAAAAAAAAAAAAAAAAACf/EABQQAQAAAAAAAAAAAAAAAAAAAAD/2gAIAQEAAD8AVN//2Q==",
    "base64",
  );
  const exifBody = Buffer.from("Exif\x00\x00FAKE_GPS_LAT_37_LON_122", "ascii");
  const segLen = Buffer.alloc(2);
  segLen.writeUInt16BE(exifBody.length + 2, 0);
  return Buffer.concat([
    baseJpeg.subarray(0, 2),
    Buffer.from([0xff, 0xe1]),
    segLen,
    exifBody,
    baseJpeg.subarray(2),
  ]);
}

test("J-11 & J-11b & J-11c Coach photo upload, coach profile page, chat avatar, unlisted 404, and invalid/EXIF image checks", async ({
  browser,
  browserName,
  request,
}) => {
  const s = `${browserName}-${Date.now()}`;
  const coachUid = `j11-sara-${s}`;
  const coachEmail = `j11-sara-${s}@example.com`;
  const coachName = `Sara ${s}`;
  const unlistedUid = `j11-hidden-${s}`;
  const unlistedEmail = `j11-hidden-${s}@example.com`;
  const unlistedName = `Hidden ${s}`;
  const memberUid = `j11-amir-${s}`;
  const memberEmail = `j11-amir-${s}@example.com`;
  const memberName = `Amir ${s}`;

  const coachTok = devToken(coachUid, coachEmail, coachName);
  const unlistedTok = devToken(unlistedUid, unlistedEmail, unlistedName);
  const memberTok = devToken(memberUid, memberEmail, memberName);

  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const coachMe = await apiJson<{ actor: { id: string } }>(request, "GET", "/v1/me", coachTok);
  await apiJson(request, "POST", `/v1/admin/actors/${coachMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });
  await apiJson(request, "PATCH", "/v1/coach/profile", coachTok, {
    bio: "Mobility & barbell coach",
    specialties: ["Strength", "Mobility"],
    accepting_clients: true,
  });

  const unlistedMe = await apiJson<{ actor: { id: string } }>(
    request,
    "GET",
    "/v1/me",
    unlistedTok,
  );
  await apiJson(request, "POST", `/v1/admin/actors/${unlistedMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });
  await apiJson(request, "PATCH", "/v1/coach/profile", unlistedTok, {
    accepting_clients: false,
  });

  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachPage = await coachCtx.newPage();
  const memberPage = await memberCtx.newPage();

  try {
    // 1. J-11: Coach signs in, opens Coach Profile, uploads a photo.
    await signInDevUI(coachPage, coachUid, coachEmail, coachName);
    await expect(coachPage).toHaveURL(/\/coach$/);
    await coachPage.getByRole("link", { name: "Profile" }).click();
    await expect(coachPage).toHaveURL(/\/coach\/profile$/);

    await coachPage.getByLabel("Coach photo file").setInputFiles({
      name: "sara.png",
      mimeType: "image/png",
      buffer: TINY_PNG_BYTES,
    });
    await coachPage.getByRole("button", { name: "Upload photo" }).click();
    await expect(coachPage.getByText("Photo updated.")).toBeVisible();
    const coachImg = coachPage.getByRole("img", { name: `${coachName} photo` }).first();
    await expect(coachImg).toBeVisible();
    const uploadedPhotoSrc = (await coachImg.getAttribute("src")) ?? "";
    expect(uploadedPhotoSrc).toContain("/dev-storage/images/");
    await expectAccessible(coachPage, "J-11 Coach Profile with custom photo");

    // 2. Member sees Sara's photo on the coach card, opens her full profile page, picks her.
    await signInDevUI(memberPage, memberUid, memberEmail, memberName);
    await expect(memberPage).toHaveURL(/\/app$/);
    const saraCard = memberPage.locator("article", { hasText: coachName });
    await expect(saraCard.getByRole("img", { name: `${coachName} photo` })).toBeVisible();
    await saraCard.getByRole("link", { name: coachName }).click();
    await expect(memberPage).toHaveURL(new RegExp(`/app/coaches/${coachMe.actor.id}$`));
    await expect(memberPage.getByRole("img", { name: `${coachName} photo` })).toBeVisible();
    await expect(memberPage.getByText("Mobility & barbell coach")).toBeVisible();
    await expectAccessible(memberPage, "J-11 Member Coach Profile page");

    await memberPage.getByRole("button", { name: `Pick ${coachName}` }).click();
    await expect(memberPage).toHaveURL(/\/app\/about-me/);
    await memberPage.getByRole("button", { name: "Later" }).click();

    // 3. Coach sends a message -> member sees coach's photo in Chat.
    const memberMe = await apiJson<{ link: { id: string } }>(request, "GET", "/v1/me", memberTok);
    await apiJson(request, "POST", `/v1/links/${memberMe.link.id}/messages`, coachTok, {
      body: "Welcome aboard!",
    });
    await memberPage.getByRole("link", { name: "Chat" }).click();
    await memberPage.evaluate(async () => {
      await window.__spotterPollNow?.();
    });
    await expect(memberPage.getByText("Welcome aboard!")).toBeVisible();
    await expect(memberPage.getByRole("img", { name: `${coachName} photo` }).first()).toBeVisible();
    await expectAccessible(memberPage, "J-11 Member Chat with coach avatar");

    // 4. Coach signs out and signs back in -> custom photo is preserved (not replaced).
    await coachPage.getByRole("button", { name: "Sign out" }).click();
    await signInDevUI(coachPage, coachUid, coachEmail, coachName);
    await coachPage.getByRole("link", { name: "Profile" }).click();
    const afterReloginSrc =
      (await coachPage
        .getByRole("img", { name: `${coachName} photo` })
        .first()
        .getAttribute("src")) ?? "";
    expect(afterReloginSrc).toContain("/dev-storage/images/");

    // 5. J-11b: Member opens their coach's profile from Me -> My coach; unlisted coach returns 404.
    await memberPage.getByRole("link", { name: "Me" }).click();
    await memberPage.getByRole("link", { name: "View coach profile" }).click();
    await expect(memberPage).toHaveURL(new RegExp(`/app/coaches/${coachMe.actor.id}$`));
    await expect(memberPage.getByText("Current coach")).toBeVisible();

    const unlistedRes = await request.get(`${E2E_API_URL}/v1/coaches/${unlistedMe.actor.id}`, {
      headers: { Authorization: `Bearer ${memberTok}` },
    });
    expect(unlistedRes.status()).toBe(404);

    // 6. J-11c: Fake image, .svg, and 20 MB file are refused (400); JPEG with EXIF comes back stripped.
    const svgRes = await request.post(`${E2E_API_URL}/v1/images`, {
      headers: { Authorization: `Bearer ${memberTok}` },
      data: {
        id: crypto.randomUUID(),
        purpose: "actor_photo",
        content_type: "image/svg+xml",
        size_bytes: 100,
      },
    });
    expect(svgRes.status()).toBe(400);

    const bigRes = await request.post(`${E2E_API_URL}/v1/images`, {
      headers: { Authorization: `Bearer ${memberTok}` },
      data: {
        id: crypto.randomUUID(),
        purpose: "actor_photo",
        content_type: "image/jpeg",
        size_bytes: 20 * 1024 * 1024,
      },
    });
    expect(bigRes.status()).toBe(400);

    const fakeId = crypto.randomUUID();
    const fakeBytes = Buffer.from("not an image at all");
    const fakeInit = await apiJson<{ upload: { url: string; headers: Record<string, string> } }>(
      request,
      "POST",
      "/v1/images",
      memberTok,
      {
        id: fakeId,
        purpose: "actor_photo",
        content_type: "image/jpeg",
        size_bytes: fakeBytes.length,
      },
    );
    await request.put(fakeInit.upload.url, { headers: fakeInit.upload.headers, data: fakeBytes });
    const fakeComplete = await request.post(`${E2E_API_URL}/v1/images/${fakeId}/complete`, {
      headers: { Authorization: `Bearer ${memberTok}` },
    });
    expect(fakeComplete.status()).toBe(400);

    const exifJpeg = makeJpegWithExif();
    expect(exifJpeg.includes(Buffer.from("FAKE_GPS"))).toBe(true);
    const exifId = crypto.randomUUID();
    const exifInit = await apiJson<{ upload: { url: string; headers: Record<string, string> } }>(
      request,
      "POST",
      "/v1/images",
      memberTok,
      {
        id: exifId,
        purpose: "actor_photo",
        content_type: "image/jpeg",
        size_bytes: exifJpeg.length,
      },
    );
    await request.put(exifInit.upload.url, { headers: exifInit.upload.headers, data: exifJpeg });
    const exifDone = await apiJson<{ url: string }>(
      request,
      "POST",
      `/v1/images/${exifId}/complete`,
      memberTok,
    );
    const downloaded = await request.get(exifDone.url);
    expect(downloaded.status()).toBe(200);
    const bodyBuf = await downloaded.body();
    expect(bodyBuf.includes(Buffer.from("FAKE_GPS"))).toBe(false);
  } finally {
    await Promise.all([coachCtx.close(), memberCtx.close()]);
  }
});
