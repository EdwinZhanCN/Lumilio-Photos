// The admin chooses an avatar from the Assets wall in Settings → Account (an
// uploaded photo), saves it with the profile and the Server keeps it; Remove
// photo clears it. View permissions lists the admin's grants.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { t } from "../support/i18n";

test("@account the avatar is chosen from the wall and saved, and the role's permissions show", async ({ page, browser, request, workspace }) => {
  test.setTimeout(150_000);
  const { username, password, token } = workspace;
  const auth = { authorization: `Bearer ${token}` };

  const painter = await browser.newPage();
  await painter.setViewportSize({ width: 400, height: 400 });
  await painter.setContent(`<body style="margin:0;background:#8e44ad"></body>`);
  const name = `avatar-${Date.now()}.jpg`;
  const upload = await request.post("/api/v1/assets", { headers: auth, multipart: { repository_id: workspace.repositoryId, file: { name, mimeType: "image/jpeg", buffer: await painter.screenshot({ type: "jpeg", quality: 90 }) } } });
  expect(upload.ok(), await upload.text()).toBe(true);
  await painter.close();
  const receipt = ((await upload.json()) as { receipt_id: string }).receipt_id;
  await expect
    .poll(async () => {
      const status = await request.get(`/api/v1/assets/batch/operations?receipt_ids=${receipt}`, { headers: auth });
      const operations = ((await status.json()) as { operations?: { terminal: boolean; success: boolean }[] }).operations ?? [];
      return operations.length === 1 && operations[0]!.terminal && operations[0]!.success;
    }, { timeout: 120_000, intervals: [500, 1_000, 2_000] })
    .toBe(true);
  const me = async () => ((await (await request.get("/api/v1/auth/me", { headers: auth })).json()) as { avatar_asset_id?: string; permissions: string[] });

  await new LoginPage(page).signIn(username, password);
  await page.goto("/settings/account");
  await page.getByRole("button", { name: t("settings.account.chooseAvatar") }).click();
  const picker = page.getByRole("dialog", { name: t("settings.account.avatarPhoto") });
  await picker.getByRole("button", { name: `Photo: ${name}` }).click();
  await expect(picker).toBeHidden();
  await page.getByRole("button", { name: t("settings.section.save"), exact: true }).click();
  await expect.poll(async () => (await me()).avatar_asset_id ?? "").not.toBe("");
  await expect(page.getByRole("button", { name: t("settings.account.changeAvatar") })).toBeVisible();

  await page.getByRole("button", { name: t("settings.account.removeAvatar") }).click();
  await page.getByRole("button", { name: t("settings.section.save"), exact: true }).click();
  await expect.poll(async () => (await me()).avatar_asset_id ?? "").toBe("");

  const granted = (await me()).permissions;
  await page.getByRole("button", { name: t("settings.account.viewPermissions") }).click();
  // One entry per permission: the list's rows are groups.
  const permissions = page.getByRole("dialog", { name: t("settings.account.permissionsTitle") });
  await expect(permissions.getByRole("list").getByRole("group")).toHaveCount(7 + granted.filter((key) => !["manage_users", "manage_settings", "view_all_assets", "manage_all_assets", "view_own_assets", "manage_own_assets", "manage_own_profile"].includes(key)).length);
  await expect(permissions.getByText(t("settings.account.permissions.granted"), { exact: true })).toHaveCount(granted.length);
  await permissions.getByRole("button", { name: t("common.close"), exact: true }).first().click();
});
