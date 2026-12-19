import type { Page } from "playwright/test";
import { expect } from "playwright/test";
import { t } from "../support/i18n";

// Fields are found by role and name: nsh gives every visible Text an
// aria-label of its own, so getByLabel would also match a field's label.
export class LoginPage {
  constructor(private readonly page: Page) {}

  async signIn(username: string, password: string, expectedURL: RegExp = /\/$/) {
    await this.page.goto("/login");
    await this.page.getByRole("textbox", { name: t("auth.login.username"), exact: true }).fill(username);
    await this.page.getByRole("button", { name: t("auth.login.continue") }).click();
    await this.page.getByRole("textbox", { name: t("auth.login.password"), exact: true }).fill(password);
    await this.page.getByRole("button", { name: t("auth.login.signIn") }).click();
    await expect(this.page).toHaveURL(expectedURL);
  }
}
