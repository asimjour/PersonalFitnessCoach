import { devices, expect, test } from "@playwright/test";
import { ADMIN_TOKEN, apiJson, devToken, expectAccessible } from "./helpers";

function phoneOptionsFor(browserName: string) {
  const phoneDevice = browserName === "webkit" ? devices["iPhone 14"] : devices["Pixel 7"];
  const { defaultBrowserType: _unused, ...opts } = phoneDevice;
  return opts;
}

test("J-1 Join by picking: coach updates profile, member sets lb and picks coach, coach sees client", async ({
  browser,
  browserName,
  request,
}) => {
  const s = `${browserName}-${Date.now()}`;
  const saraUid = `j1-sara-${s}`;
  const saraEmail = `j1-sara-${s}@example.com`;
  const saraName = `Sara ${s}`;
  const saraBio = `Strength and hypertrophy coach (${s})`;
  const amirUid = `j1-amir-${s}`;
  const amirEmail = `j1-amir-${s}@example.com`;
  const amirName = `Amir ${s}`;

  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const saraMe = await apiJson<{ actor: { id: string } }>(
    request,
    "GET",
    "/v1/me",
    devToken(saraUid, saraEmail, saraName),
  );
  await apiJson(request, "POST", `/v1/admin/actors/${saraMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });

  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachPage = await coachCtx.newPage();
  const memberPage = await memberCtx.newPage();

  try {
    // 1. Coach Sara signs in and fills in her profile.
    await coachPage.goto("/signin");
    await coachPage.getByLabel("Dev UID").fill(saraUid);
    await coachPage.getByLabel("Email").fill(saraEmail);
    await coachPage.getByLabel("Display name (optional)").fill(saraName);
    await coachPage.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(coachPage).toHaveURL(/\/coach$/);

    await coachPage.getByRole("link", { name: "Profile" }).click();
    await expect(coachPage).toHaveURL(/\/coach\/profile$/);
    await coachPage.getByLabel("Bio").fill(saraBio);
    await coachPage.getByLabel("Specialties (comma-separated)").fill("strength, hypertrophy");
    await coachPage.getByRole("button", { name: "Save profile" }).click();
    await expect(coachPage.getByRole("status")).toContainText("Profile saved.");
    await expectAccessible(coachPage, "Coach Profile (J-1)");

    // 2. Member Amir signs in, sets lb, sees Sara's card, picks her, sees empty Today message.
    await memberPage.goto("/signin");
    await memberPage.getByLabel("Dev UID").fill(amirUid);
    await memberPage.getByLabel("Email").fill(amirEmail);
    await memberPage.getByLabel("Display name (optional)").fill(amirName);
    await memberPage.getByRole("button", { name: "Sign in", exact: true }).click();

    await expect(memberPage).toHaveURL(/\/app$/);
    await memberPage.getByLabel("Weight unit").selectOption("lb");
    await memberPage.getByRole("button", { name: "Save details" }).click();
    await expect(memberPage.getByRole("status")).toContainText("Details saved.");
    await expect(memberPage.getByText(saraBio)).toBeVisible();
    await expectAccessible(memberPage, "Member Choose Coach (J-1)");

    await memberPage.getByRole("button", { name: `Pick ${saraName}` }).click();
    await expect(memberPage).toHaveURL(/\/app\/about-me/);
    await memberPage.getByRole("button", { name: "Later" }).click();
    await expect(memberPage.getByText("Your coach is preparing your sessions")).toBeVisible();
    await expectAccessible(memberPage, "Member Today after picking coach (J-1)");

    // 3. Coach Sara sees Amir in her Clients list.
    await coachPage.getByRole("link", { name: "Clients", exact: true }).click();
    await expect(coachPage).toHaveURL(/\/coach\/clients$/);
    await expect(coachPage.getByRole("cell", { name: new RegExp(amirName) })).toBeVisible();
    await expectAccessible(coachPage, "Coach Clients list (J-1)");
  } finally {
    await coachCtx.close();
    await memberCtx.close();
  }
});

test("J-1b Join by invitation: coach creates invite, member accepts signed-out link, third member sees already used", async ({
  browser,
  browserName,
  request,
}) => {
  const s = `${browserName}-${Date.now()}`;
  const saraUid = `j1b-sara-${s}`;
  const saraEmail = `j1b-sara-${s}@example.com`;
  const m1Uid = `j1b-m1-${s}`;
  const m1Email = `j1b-m1-${s}@example.com`;
  const m2Uid = `j1b-m2-${s}`;
  const m2Email = `j1b-m2-${s}@example.com`;

  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const saraMe = await apiJson<{ actor: { id: string } }>(
    request,
    "GET",
    "/v1/me",
    devToken(saraUid, saraEmail, "Sara"),
  );
  await apiJson(request, "POST", `/v1/admin/actors/${saraMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });

  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const m1Ctx = await browser.newContext(phoneOptionsFor(browserName));
  const m2Ctx = await browser.newContext(phoneOptionsFor(browserName));
  const coachPage = await coachCtx.newPage();
  const m1Page = await m1Ctx.newPage();
  const m2Page = await m2Ctx.newPage();

  try {
    // Sara creates an invitation.
    await coachPage.goto("/signin");
    await coachPage.getByLabel("Dev UID").fill(saraUid);
    await coachPage.getByLabel("Email").fill(saraEmail);
    await coachPage.getByLabel("Display name (optional)").fill("Sara");
    await coachPage.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(coachPage).toHaveURL(/\/coach$/);

    await coachPage.getByRole("link", { name: "Invitations" }).click();
    await coachPage.getByRole("button", { name: "Create invitation" }).click();
    const urlInput = coachPage.getByLabel("Invitation URL");
    await expect(urlInput).toBeVisible();
    const inviteURL = await urlInput.inputValue();
    expect(inviteURL).toContain("/invite/");
    await expectAccessible(coachPage, "Coach Invitations (J-1b)");

    const invitePath = new URL(inviteURL).pathname;

    // Member 1 opens link signed out, signs in, accepts, lands on Today with Sara.
    await m1Page.goto(invitePath);
    await expect(m1Page.getByRole("button", { name: "Sign in to continue" })).toBeVisible();
    await expectAccessible(m1Page, "Invite signed out (J-1b)");

    await m1Page.getByRole("button", { name: "Sign in to continue" }).click();
    await m1Page.getByLabel("Dev UID").fill(m1Uid);
    await m1Page.getByLabel("Email").fill(m1Email);
    await m1Page.getByLabel("Display name (optional)").fill("Nadia");
    await m1Page.getByRole("button", { name: "Sign in", exact: true }).click();

    await expect(m1Page).toHaveURL(new RegExp(`${invitePath}$`));
    await expect(m1Page.getByText("Sara")).toBeVisible();
    await expectAccessible(m1Page, "Invite detail (J-1b)");

    await m1Page.getByRole("button", { name: "Accept invitation" }).click();
    await expect(m1Page).toHaveURL(/\/app\/about-me/);
    await m1Page.getByRole("button", { name: "Later" }).click();
    await expect(m1Page).toHaveURL(/\/app$/);
    await expect(m1Page.getByText(/Coach:\s*Sara/)).toBeVisible();
    await expect(m1Page.getByText("Your coach is preparing your sessions")).toBeVisible();

    // Third member opens the same link and sees "already used".
    await m2Page.goto(invitePath);
    await m2Page.getByRole("button", { name: "Sign in to continue" }).click();
    await m2Page.getByLabel("Dev UID").fill(m2Uid);
    await m2Page.getByLabel("Email").fill(m2Email);
    await m2Page.getByLabel("Display name (optional)").fill("Tariq");
    await m2Page.getByRole("button", { name: "Sign in", exact: true }).click();

    await expect(m2Page).toHaveURL(new RegExp(`${invitePath}$`));
    await expect(m2Page.getByRole("alert")).toContainText(/already been used/i);
    await expectAccessible(m2Page, "Invite already used (J-1b)");
  } finally {
    await coachCtx.close();
    await m1Ctx.close();
    await m2Ctx.close();
  }
});

test("J-1c Auto-assign and AI label: member sees AI coach badge and auto-assigns", async ({
  browser,
  browserName,
  request,
}) => {
  const s = `${browserName}-${Date.now()}`;
  const supUid = `j1c-sup-${s}`;
  const supEmail = `j1c-sup-${s}@example.com`;
  const memUid = `j1c-mem-${s}`;
  const memEmail = `j1c-mem-${s}@example.com`;
  const maxName = `Max ${s}`;

  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);
  const supMe = await apiJson<{ actor: { id: string } }>(
    request,
    "GET",
    "/v1/me",
    devToken(supUid, supEmail, "Supervisor Sara"),
  );
  await apiJson(request, "POST", `/v1/admin/actors/${supMe.actor.id}/role`, ADMIN_TOKEN, {
    role: "coach",
  });
  // Turn off accepting_clients on supervisor so AI coach Max is clearly visible & assignable.
  await apiJson(
    request,
    "PATCH",
    "/v1/coach/profile",
    devToken(supUid, supEmail, "Supervisor Sara"),
    {
      accepting_clients: false,
    },
  );

  const createdAgent = await apiJson<{ actor: { id: string } }>(
    request,
    "POST",
    "/v1/admin/agents",
    ADMIN_TOKEN,
    {
      display_name: maxName,
      role: "coach",
      bio: "24/7 AI coach",
      specialties: ["strength"],
    },
  );
  await apiJson(
    request,
    "PUT",
    `/v1/admin/coaches/${createdAgent.actor.id}/supervisor`,
    ADMIN_TOKEN,
    { supervisor_id: supMe.actor.id },
  );

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const memberPage = await memberCtx.newPage();

  try {
    await memberPage.goto("/signin");
    await memberPage.getByLabel("Dev UID").fill(memUid);
    await memberPage.getByLabel("Email").fill(memEmail);
    await memberPage.getByLabel("Display name (optional)").fill("Leila");
    await memberPage.getByRole("button", { name: "Sign in", exact: true }).click();

    await expect(memberPage).toHaveURL(/\/app$/);
    const maxCard = memberPage.locator("article", { hasText: maxName });
    await expect(maxCard).toBeVisible();
    await expect(maxCard.getByText("AI coach", { exact: true })).toBeVisible();
    await expectAccessible(memberPage, "Member Choose AI Coach (J-1c)");

    await memberPage.getByRole("button", { name: "Assign me a coach" }).click();
    await expect(memberPage).toHaveURL(/\/app\/about-me/);
    await memberPage.getByRole("button", { name: "Later" }).click();
    await expect(memberPage.getByText("Your coach is preparing your sessions")).toBeVisible();
  } finally {
    await memberCtx.close();
  }
});
