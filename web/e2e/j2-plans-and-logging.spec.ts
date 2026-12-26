import { randomUUID } from "node:crypto";
import { devices, expect, test, type APIRequestContext } from "@playwright/test";
import { ADMIN_TOKEN, apiJson, devToken, expectAccessible } from "./helpers";

function phoneOptionsFor(browserName: string) {
  const phoneDevice = browserName === "webkit" ? devices["iPhone 14"] : devices["Pixel 7"];
  const { defaultBrowserType: _unused, ...opts } = phoneDevice;
  return opts;
}

async function setupLinkedCoachAndMember(
  request: APIRequestContext,
  tag: string,
  unitPref: "kg" | "lb" = "lb",
) {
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
  await apiJson(request, "PATCH", "/v1/me", amirTok, { unit_pref: unitPref });
  const link = await apiJson<{ id: string }>(request, "POST", "/v1/me/coach", amirTok, {
    coach_id: saraMe.actor.id,
  });

  const exPage = await apiJson<{ items: { id: string; name: string }[] }>(
    request,
    "GET",
    "/v1/exercises?limit=5",
    saraTok,
  );
  const exerciseId = exPage.items[0]!.id;

  return {
    saraUid,
    saraEmail,
    saraName,
    saraTok,
    amirUid,
    amirEmail,
    amirName,
    amirTok,
    linkId: link.id,
    exerciseId,
  };
}

test("J-2 Plan and log: 5 sessions -> 4 visible, log in lb -> kg, 24h reveal, visible-session edit tag", async ({
  browser,
  browserName,
  request,
}) => {
  const tag = `j2-${browserName}-${Date.now()}`;
  const env = await setupLinkedCoachAndMember(request, tag, "lb");

  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachPage = await coachCtx.newPage();
  const memberPage = await memberCtx.newPage();

  try {
    // Sign in coach Sara and navigate to Amir's queue.
    await coachPage.goto("/signin");
    await coachPage.getByLabel("Dev UID").fill(env.saraUid);
    await coachPage.getByLabel("Email").fill(env.saraEmail);
    await coachPage.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(coachPage).toHaveURL(/\/coach$/);

    await coachPage.goto(`/coach/clients/${env.linkId}`);
    await expect(coachPage.getByRole("heading", { name: env.amirName })).toBeVisible();

    // Sara creates 5 sessions via UI (first session via UI, remaining 4 via UI for speed/cleanliness).
    for (let i = 1; i <= 5; i += 1) {
      await coachPage.getByRole("button", { name: "New session" }).click();
      await coachPage.getByLabel("Session title").fill(`Session ${i}`);
      await coachPage.getByRole("button", { name: "Add exercise" }).click();
      await coachPage.getByLabel("Target sets").fill("2");
      await coachPage.getByLabel("Target reps").fill("5");
      await coachPage.getByRole("button", { name: "Create session" }).click();
      await expect(coachPage.getByText(`#` + i + ` Session ${i}`)).toBeVisible();
    }

    // Queue badges: 4 visible, 1 hidden.
    await expect(
      coachPage.locator("article", { hasText: "#1 Session 1" }).getByText("visible"),
    ).toBeVisible();
    await expect(
      coachPage.locator("article", { hasText: "#5 Session 5" }).getByText("hidden"),
    ).toBeVisible();
    await expectAccessible(coachPage, "Coach Queue tab (J-2)");

    // Member Amir signs in and sees exactly 4 visible sessions at phone size.
    await memberPage.goto("/signin");
    await memberPage.getByLabel("Dev UID").fill(env.amirUid);
    await memberPage.getByLabel("Email").fill(env.amirEmail);
    await memberPage.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(memberPage).toHaveURL(/\/app$/);

    await expect(memberPage.locator("article")).toHaveCount(4);
    await expect(memberPage.getByText("Session 5")).toHaveCount(0);
    await expectAccessible(memberPage, "Member Today with 4 sessions (J-2)");

    // Amir opens Session 1, starts workout, logs 220.5 lb (~100 kg), finishes, submits check-in without pain.
    await memberPage.getByRole("link", { name: "Open Session 1" }).click();
    await expect(memberPage.getByRole("heading", { name: "Session 1" })).toBeVisible();
    await memberPage.getByRole("link", { name: "Start workout" }).click();

    const firstWeight = memberPage.getByLabel("Weight (Set 1)");
    await firstWeight.fill("220.5");
    await memberPage.getByRole("button", { name: "Finish workout" }).click();

    await expect(memberPage).toHaveURL(/\/app\/check-in\//);
    await memberPage.getByRole("button", { name: "Submit check-in" }).click();

    // Verify 3 visible sessions and "Next session appears in 1 day".
    await expect(memberPage).toHaveURL(/\/app$/);
    await expect(memberPage.locator("article")).toHaveCount(3);
    await expect(memberPage.getByText(/Next session appears in 1 day/i)).toBeVisible();

    // Verify weight reached the API in kg (~100 kg).
    const history = await apiJson<{ items: { sets: { weight_kg: number | null }[] }[] }>(
      request,
      "GET",
      `/v1/links/${env.linkId}/history`,
      env.amirTok,
    );
    expect(history.items[0]!.sets[0]!.weight_kg).toBeCloseTo(100, 1);

    // Sara's queue now shows 3 visible and 1 scheduled.
    await coachPage.reload();
    await expect(
      coachPage.locator("article", { hasText: "Session 5" }).getByText(/scheduled/i),
    ).toBeVisible();

    // Advance clock 24h -> Amir sees 4 sessions again.
    await apiJson(request, "POST", "/v1/admin/clock/advance", ADMIN_TOKEN, { seconds: 86400 });
    await memberPage.reload();
    await expect(memberPage.locator("article")).toHaveCount(4);
    await expect(memberPage.getByText("Session 5")).toBeVisible();

    // Sara edits visible Session 2 -> sees warning; Amir polls and sees "Updated by your coach".
    await coachPage.reload();
    await coachPage.getByRole("button", { name: "Edit Session 2" }).click();
    await expect(coachPage.getByRole("alert")).toContainText("Your client can see this session");
    await coachPage.getByLabel("Session notes").fill("Updated tempo");
    await coachPage.getByRole("button", { name: "Save changes" }).click();
    await expect(coachPage.getByText("Updated tempo")).toBeVisible();

    await memberPage.evaluate(() => window.__spotterPollNow?.());
    const sess2Card = memberPage.locator("article", { hasText: "Session 2" });
    await expect(sess2Card.getByText("Updated by your coach")).toBeVisible();
  } finally {
    await coachCtx.close();
    await memberCtx.close();
  }
});

test("J-2b Reload safety: sets persist across reload, offline Finish shows Not sent yet, Retry creates single log", async ({
  browser,
  browserName,
  request,
}) => {
  const tag = `j2b-${browserName}-${Date.now()}`;
  const env = await setupLinkedCoachAndMember(request, tag, "kg");

  const sess = await apiJson<{ id: string }>(
    request,
    "POST",
    `/v1/links/${env.linkId}/sessions`,
    env.saraTok,
    {
      title: "Reload Test Session",
      exercises: [{ exercise_id: env.exerciseId, target_sets: 2, target_reps: "6" }],
    },
  );

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const memberPage = await memberCtx.newPage();

  try {
    await memberPage.goto("/signin");
    await memberPage.getByLabel("Dev UID").fill(env.amirUid);
    await memberPage.getByLabel("Email").fill(env.amirEmail);
    await memberPage.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(memberPage).toHaveURL(/\/app$/);

    await memberPage.goto(`/app/sessions/${sess.id}/log`);
    await memberPage.getByLabel("Weight (Set 1)").fill("85");
    await memberPage.getByLabel("Weight (Set 2)").fill("90");

    // Reload page -> sets are restored from localStorage (W-M1).
    await memberPage.reload();
    await expect(memberPage.getByLabel("Weight (Set 1)")).toHaveValue("85");
    await expect(memberPage.getByLabel("Weight (Set 2)")).toHaveValue("90");

    // Block network on log endpoint -> Finish shows "Not sent yet".
    await memberPage.route("**/v1/sessions/*/log", (route) => route.abort());
    await memberPage.getByRole("button", { name: "Finish workout" }).click();
    await expect(memberPage.getByText("Not sent yet")).toBeVisible();

    // Unblock network and click Retry -> succeeds with single log in History.
    await memberPage.unroute("**/v1/sessions/*/log");
    await memberPage.getByRole("button", { name: "Retry" }).click();
    await expect(memberPage).toHaveURL(/\/app\/check-in\//);

    await memberPage.getByRole("button", { name: "Later" }).click();
    await memberPage.getByRole("link", { name: "History" }).click();
    await expect(memberPage.locator("article", { hasText: "Reload Test Session" })).toHaveCount(1);
  } finally {
    await memberCtx.close();
  }
});

test("J-2c Pain check-in form: pain without area disables Submit; selecting knee_left submits", async ({
  browser,
  browserName,
  request,
}) => {
  const tag = `j2c-${browserName}-${Date.now()}`;
  const env = await setupLinkedCoachAndMember(request, tag, "kg");

  const sess = await apiJson<{ id: string }>(
    request,
    "POST",
    `/v1/links/${env.linkId}/sessions`,
    env.saraTok,
    {
      title: "Knee Check Session",
      exercises: [{ exercise_id: env.exerciseId, target_sets: 1, target_reps: "5" }],
    },
  );
  const srvTime = await apiJson<{ now: string }>(request, "GET", "/v1/time", env.amirTok);
  const log = await apiJson<{ id: string }>(
    request,
    "POST",
    `/v1/sessions/${sess.id}/log`,
    env.amirTok,
    {
      id: randomUUID(),
      completed_at: srvTime.now,
      sets: [
        {
          id: randomUUID(),
          exercise_id: env.exerciseId,
          set_number: 1,
          reps: 5,
          weight_kg: 60,
        },
      ],
    },
  );

  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const memberPage = await memberCtx.newPage();

  try {
    await memberPage.goto("/signin");
    await memberPage.getByLabel("Dev UID").fill(env.amirUid);
    await memberPage.getByLabel("Email").fill(env.amirEmail);
    await memberPage.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(memberPage).toHaveURL(/\/app$/);

    await memberPage.goto(`/app/check-in/${log.id}`);
    await memberPage.getByLabel("Yes, pain").check();
    const submitBtn = memberPage.getByRole("button", { name: "Submit check-in" });
    await expect(submitBtn).toBeDisabled();

    await memberPage.getByRole("button", { name: "knee_left" }).click();
    await expect(submitBtn).toBeEnabled();
    await expectAccessible(memberPage, "Pain check-in form (J-2c)");

    await submitBtn.click();
    await expect(memberPage).toHaveURL(/\/app$/);
  } finally {
    await memberCtx.close();
  }
});

test("J-2d Profile conflict: member saves first, coach sees newer version and reapplies edits", async ({
  browser,
  browserName,
  request,
}) => {
  const tag = `j2d-${browserName}-${Date.now()}`;
  const env = await setupLinkedCoachAndMember(request, tag, "kg");

  const coachCtx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const memberCtx = await browser.newContext(phoneOptionsFor(browserName));
  const coachPage = await coachCtx.newPage();
  const memberPage = await memberCtx.newPage();

  try {
    await coachPage.goto("/signin");
    await coachPage.getByLabel("Dev UID").fill(env.saraUid);
    await coachPage.getByLabel("Email").fill(env.saraEmail);
    await coachPage.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(coachPage).toHaveURL(/\/coach$/);

    await memberPage.goto("/signin");
    await memberPage.getByLabel("Dev UID").fill(env.amirUid);
    await memberPage.getByLabel("Email").fill(env.amirEmail);
    await memberPage.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(memberPage).toHaveURL(/\/app$/);

    // Both open the profile at version 0.
    await coachPage.goto(`/coach/clients/${env.linkId}?tab=profile`);
    await expect(coachPage.getByText("Training profile (version 0)")).toBeVisible();
    await memberPage.goto("/app/me");
    await expect(memberPage.getByText("Training profile (version 0)")).toBeVisible();

    // Member saves first -> version 1.
    await memberPage.getByLabel("Goals").fill("Squat 140kg cleanly");
    await memberPage.getByRole("button", { name: "Save training profile" }).click();
    await expect(memberPage.getByText("Training profile saved (version 1).")).toBeVisible();

    // Coach saves from stale version 0 -> sees conflict with version 1, reapplies, saves version 2.
    await coachPage.getByLabel("Coach summary").fill("Strong hinge, work ankle mobility");
    await coachPage.getByRole("button", { name: "Save profile" }).click();
    await expect(coachPage.getByRole("alert")).toContainText("now version 1");
    await expect(coachPage.getByRole("alert")).toContainText("Squat 140kg cleanly");

    await coachPage.getByRole("button", { name: "Reapply my edits onto v1" }).click();
    await coachPage.getByRole("button", { name: "Save profile" }).click();
    await expect(coachPage.getByText("Training profile saved (version 2).")).toBeVisible();
    await expectAccessible(coachPage, "Coach Profile tab after conflict resolution (J-2d)");
  } finally {
    await coachCtx.close();
    await memberCtx.close();
  }
});
