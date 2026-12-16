// The probe's copy of web/e2e/pages/agent.page.ts. Parity change: the
// island's prompt and follow-up are textboxes (nsh's Input takes no role; the
// `/` and `@` pickers that make them comboboxes come later). Specs that read a
// receipt in the panel's `status` read it in its polite live region: nsh has
// no status role (`statusRegion` below).
import type { Locator, Page, Response } from "playwright/test";
import { expect } from "playwright/test";
import { t } from "../support/i18n";

const named = (key: string, vars?: Record<string, string | number>) => ({
  name: t(key, vars),
  exact: true,
});

/**
 * Resolves with the next POST the page sends to an agent endpoint, such as
 * `/api/v1/agent/chat` or `/api/v1/agent/chat/resume`. Start waiting before
 * the action that sends it.
 */
export function agentPost(page: Page, pathname: string): Promise<Response> {
  return page.waitForResponse(
    (response) =>
      response.request().method() === "POST" && new URL(response.url()).pathname === pathname,
  );
}

/**
 * The right-edge Agent panel. It has no top-bar toggle: it opens from the
 * island's trace ({@link AgentIsland.openInPanel}) or from the asset
 * viewer's agent button.
 */
export class AgentPanel {
  readonly root: Locator;

  constructor(page: Page) {
    this.root = page.getByRole("complementary", named("lumilio.dock.title"));
  }

  get composer(): Locator {
    return this.root.getByRole("textbox", named("lumilio.input.label"));
  }

  button(key: string, vars?: Record<string, string | number>): Locator {
    return this.root.getByRole("button", named(key, vars));
  }

  async send(prompt: string) {
    await this.composer.fill(prompt);
    await this.button("lumilio.input.send").click();
  }
}

/**
 * The top bar's Search / Agent Island. Its toggle turns the search field into
 * the agent's prompt; a turn then runs, waits for approval, or settles as a
 * trace that can be expanded and continued in the panel.
 */
export class AgentIsland {
  readonly root: Locator;

  constructor(private readonly page: Page) {
    this.root = page.getByRole("banner");
  }

  /** The first prompt; after a turn settles the expanded field is a follow-up. */
  get prompt(): Locator {
    return this.root.getByRole("textbox", named("lumilio.input.prompt"));
  }

  get followUp(): Locator {
    return this.root.getByRole("textbox", named("lumilio.island.followUp"));
  }

  button(key: string, vars?: Record<string, string | number>): Locator {
    return this.root.getByRole("button", named(key, vars));
  }

  /** Shown once a turn has settled, while the trace is collapsed. */
  get expandTrace(): Locator {
    return this.button("lumilio.island.expand");
  }

  /** Turns the search field into the agent's prompt. */
  async activate() {
    await this.button("lumilio.island.activate").click();
    await expect(this.prompt).toBeVisible();
  }

  /** Opens the island's `/` or `@` picker, a listbox named for what it picks. */
  async openPicker(trigger: "/" | "@"): Promise<Locator> {
    await this.prompt.fill(trigger);
    return this.root.getByRole(
      "listbox",
      named(trigger === "/" ? "lumilio.mention.quickActions" : "lumilio.mention.mention"),
    );
  }

  async send(prompt: string) {
    await this.prompt.fill(prompt);
    await this.button("lumilio.input.send").click();
  }

  /** Waits for the turn to settle, then expands its trace. */
  async expand() {
    await this.expandTrace.click();
    await expect(this.button("lumilio.island.collapse")).toBeVisible();
  }

  /** Expands the settled trace and continues it in the Agent panel. */
  async openInPanel(): Promise<AgentPanel> {
    await this.expand();
    // A music result step draws its own "Open in the Agent panel" button
    // beside the trace's; both open the same panel.
    await this.root.getByRole("button", named("lumilio.island.openInPanel")).first().click();
    const panel = new AgentPanel(this.page);
    await expect(panel.root).toBeVisible();
    return panel;
  }
}

/** A receipt's announcement: web/'s role=status, nsh's polite live region (parity log). */
export function statusRegion(panel: AgentPanel): Locator {
  return panel.root.locator('[aria-live="polite"]');
}
