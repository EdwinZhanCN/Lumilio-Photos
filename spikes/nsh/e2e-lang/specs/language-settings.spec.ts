// Phase 2 probe: the settings half of the frozen language-switch.spec.ts,
// with its helpers copied unchanged. The Storage and Assets halves wait for
// Phases 3 and 4.
import type { Page } from "playwright/test";
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { t, tz } from "../support/i18n";

function documentLanguage(page: Page): Promise<string> {
  return page.evaluate(() => document.documentElement.lang);
}

/** The visible sidebar entry; the shell renders one per layout. */
function sidebarLink(page: Page, name: string) {
  return page.getByRole("link", { name, exact: true }).filter({ visible: true }).first();
}

async function chooseLanguage(page: Page, control: string, option: "English" | "中文") {
  await page
    .getByRole("radiogroup", { name: control, exact: true })
    .getByRole("radio", { name: option, exact: true })
    .click();
}

test("the interface switches to 中文 from Appearance, keeps it across a reload, and switches back", async ({ page, workspace }) => {
  test.setTimeout(120_000);
  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await page.goto("/settings?tab=appearance");
  expect(await documentLanguage(page)).toBe("en");

  await chooseLanguage(page, t("settings.language"), "中文");
  await expect.poll(() => documentLanguage(page)).toBe("zh");
  await page.reload();
  await expect.poll(() => documentLanguage(page)).toBe("zh");
  await expect(sidebarLink(page, tz("shell.nav.settings"))).toBeVisible();

  await page.goto("/settings?tab=appearance");
  await chooseLanguage(page, tz("settings.language"), "English");
  await expect.poll(() => documentLanguage(page)).toBe("en");
  await expect(sidebarLink(page, t("shell.nav.settings"))).toBeVisible();
});
