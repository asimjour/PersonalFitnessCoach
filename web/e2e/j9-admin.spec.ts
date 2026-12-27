import { expect, test, type Page } from "@playwright/test";
import { ADMIN_TOKEN, apiJson, expectAccessible } from "./helpers";

async function signInDevUI(page: Page, uid: string, email: string, name: string) {
  await page.goto("/signin");
  await page.getByLabel("Dev UID").fill(uid);
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Display name (optional)").fill(name);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
}

test("J-9 Admin page: promote user to coach, create agent showing key once then prefix on reload, issue/revoke keys, set supervisor, link/unlink assistant", async ({
  browser,
  request,
  browserName,
}) => {
  const tag = `j9-${browserName}-${Date.now()}`;
  const candidateUid = `${tag}-candidate`;
  const candidateEmail = `${tag}-candidate@example.com`;
  const candidateName = `Candidate ${tag}`;

  // Ensure admin exists via GET /v1/me.
  await apiJson(request, "GET", "/v1/me", ADMIN_TOKEN);

  const memberCtx = await browser.newContext({ viewport: { width: 390, height: 844 } });
  const adminCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const userPage = await memberCtx.newPage();
  const adminPage = await adminCtx.newPage();

  try {
    // 1. Newly signed-in user starts on the member view (/app).
    await signInDevUI(userPage, candidateUid, candidateEmail, candidateName);
    await expect(userPage).toHaveURL(/\/app$/);

    // 2. Admin signs in and lands on /admin.
    await signInDevUI(adminPage, "admin-j9", "admin@example.com", "Admin");
    await expect(adminPage).toHaveURL(/\/admin$/);
    await expect(
      adminPage.getByRole("heading", { level: 1, name: "Admin", exact: true }),
    ).toBeVisible();
    await expectAccessible(adminPage, "J-9 /admin initial");

    // 3. Admin promotes newly signed-in user to coach from /admin.
    const candidateCard = adminPage.getByLabel(`Actor ${candidateName}`);
    await expect(candidateCard).toBeVisible();
    await candidateCard.getByLabel(`Role for ${candidateName}`).selectOption("coach");
    await candidateCard.getByRole("button", { name: "Save role" }).click();
    await expect(adminPage.getByText(`Updated ${candidateName} to coach.`)).toBeVisible();

    // 4. Promoted user's next page load shows the coach view (/coach).
    await userPage.goto("/");
    await expect(userPage).toHaveURL(/\/coach$/);

    // 5. Admin creates an AI coach agent -> sees full API key once with Copy button and warning.
    const aiCoachName = `Max ${tag}`;
    await adminPage.getByLabel("Display name").fill(aiCoachName);
    await adminPage.getByLabel("Agent type").selectOption("coach");
    await adminPage.getByRole("button", { name: "Create agent" }).click();

    const revealedKeyEl = adminPage.getByTestId("revealed-api-key");
    await expect(revealedKeyEl).toBeVisible();
    const fullKey = (await revealedKeyEl.textContent())?.trim() ?? "";
    expect(fullKey.startsWith("spk_")).toBe(true);
    const prefix = (await adminPage.getByTestId("revealed-api-prefix").textContent())?.trim() ?? "";
    expect(prefix.length).toBeGreaterThan(0);
    expect(fullKey.includes(prefix)).toBe(true);
    await expect(adminPage.getByRole("button", { name: "Copy key" })).toBeVisible();
    await expect(adminPage.getByText(/shown only once/i)).toBeVisible();

    // 6. Reloading /admin hides the full key and shows only the prefix.
    await adminPage.reload();
    await expect(adminPage.getByTestId("revealed-api-key")).toHaveCount(0);
    const aiCoachCard = adminPage.getByLabel(`Actor ${aiCoachName}`);
    await expect(aiCoachCard).toBeVisible();
    await expect(aiCoachCard.getByText(prefix)).toBeVisible();
    await expect(adminPage.locator("body")).not.toContainText(fullKey);

    // 7. Admin issues a second key, revokes the first key, and assigns promoted coach as supervisor.
    await aiCoachCard.getByLabel(`New key label for ${aiCoachName} (optional)`).fill("backup");
    await aiCoachCard.getByRole("button", { name: "Issue key" }).click();
    await expect(adminPage.getByTestId("revealed-api-key")).toBeVisible();
    await aiCoachCard.getByRole("button", { name: "Revoke" }).first().click();
    await expect(aiCoachCard.getByText("Revoked")).toBeVisible();

    await aiCoachCard.getByLabel(`Supervisor for ${aiCoachName}`).selectOption({
      label: `${candidateName} (coach)`,
    });
    await aiCoachCard.getByRole("button", { name: "Save supervisor" }).click();
    await expect(adminPage.getByText(`Updated supervisor for ${aiCoachName}.`)).toBeVisible();

    // 8. Admin creates an assistant agent, links it to the human coach, and unlinks it.
    const assistantName = `Helper ${tag}`;
    await adminPage.getByLabel("Display name").fill(assistantName);
    await adminPage.getByLabel("Agent type").selectOption("none");
    await adminPage.getByRole("button", { name: "Create agent" }).click();

    const assistantCard = adminPage.getByLabel(`Actor ${assistantName}`);
    await expect(assistantCard).toBeVisible();
    await assistantCard
      .getByLabel(`Link ${assistantName} to coach`)
      .selectOption({ label: candidateName });
    await assistantCard.getByRole("button", { name: "Link coach" }).click();
    const unlinkBtn = assistantCard.getByRole("button", { name: `Unlink ${candidateName}` });
    await expect(unlinkBtn).toBeVisible();
    await unlinkBtn.click();
    await expect(adminPage.getByText(`Unlinked ${assistantName} from coach.`)).toBeVisible();
    await expectAccessible(adminPage, "J-9 /admin after mutations");
  } finally {
    await Promise.all([memberCtx.close(), adminCtx.close()]);
  }
});
