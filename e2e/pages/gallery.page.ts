import type { Page } from "playwright/test";
import { t } from "../support/i18n";

/**
 * Chooses a Repository in the browse scope select of an assets page. The scope
 * is a combobox with a popup of options, not a native `<select>`; an option's
 * name contains the Repository's name, so the name alone is enough.
 */
export async function chooseBrowseScope(page: Page, repositoryName: string) {
  await page
    .getByRole("combobox", { name: t("assets.assetsPageHeader.scope.title") })
    .filter({ visible: true })
    .click();
  await page.getByRole("option", { name: repositoryName }).click();
}

export class GalleryPage {
  constructor(private readonly page: Page) {}

  /**
   * Narrows the gallery to one repository. The default view spans every
   * repository, so assertions that skip this depend on how much unrelated media
   * the instance happens to hold.
   */
  async scopeTo(repositoryName: string) {
    await this.page.goto("/assets");
    await chooseBrowseScope(this.page, repositoryName);
  }
}
