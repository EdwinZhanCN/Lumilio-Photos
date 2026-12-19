// Ported from web/e2e/specs/events.spec.ts for frontend/. The journey and
// every check are the frozen test's, through probe stand-ins of its fixture:
// the probe admin and Primary Repository, and a screenshot JPEG carrying the
// pinned photograph's capture time and GPS (support/exif.ts). No locator
// changes.
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";
import { uploadThroughDialog } from "../pages/upload.page";
import { api } from "../support/api";
import { uniqueJpeg } from "../support/assets";
import type { components } from "../../../../web/src/lib/http-commons/schema.d.ts";

type EventList = components["schemas"]["EventListPageDTO"];
type EventAssets = components["schemas"]["EventAssetsPageDTO"];
type EventRebuildStatus = components["schemas"]["EventRebuildStatusDTO"];
type EventMutation = components["schemas"]["EventMutationResponseDTO"];
type EventShare = components["schemas"]["CreateShareLinkResponseDTO"];
type PublicShare = components["schemas"]["PublicShareMetadataDTO"];

test("@smoke Events rebuild, correct, redirect, and freeze a share snapshot", async ({
  page,
  workspace,
}) => {
  test.setTimeout(120_000);
  await new LoginPage(page).signIn(workspace.username, workspace.password);

  const eventFilenames = [
    `e2e-event-${workspace.username}-1.jpg`,
    `e2e-event-${workspace.username}-2.jpg`,
  ];
  await uploadThroughDialog(
    page,
    workspace.repositoryName,
    eventFilenames.map((name) => ({
      name,
      mimeType: "image/jpeg",
      buffer: uniqueJpeg(workspace.authIsolationSource, `lumilio-events:${name}`),
    })),
  );

  // Event topology is derived from capture facts, and those land after the
  // asset row: taken_time first holds the file mtime and is replaced when the
  // analyze stage extracts EXIF (which also writes the fixture's GPS). Until
  // both photos carry EXIF, the projection legitimately passes through a
  // split state (one photo at its 2025 capture time, the other at upload
  // time) and keeps republishing while the spec edits the Event. Wait for the
  // extracted facts so the rebuild below is the settled topology.
  for (const filename of eventFilenames) {
    await expect(async () => {
      const result = await api<components["schemas"]["QueryAssetsResponseDTO"]>(
        "/api/v1/assets/list",
        {
          method: "POST",
          token: workspace.token,
          body: JSON.stringify({
            query: filename,
            search_type: "filename",
            filter: { repository_id: workspace.repositoryId },
            pagination: { limit: 10, offset: 0 },
            stack_mode: "expanded",
          }),
        },
      );
      expect(result.items?.length).toBe(1);
      expect(result.items?.[0]?.media_item?.primary_asset?.gps_latitude).toBeDefined();
    }).toPass({ timeout: 60_000 });
  }

  const rebuild = await api<{ run_id?: string }>("/api/v1/events/rebuild", {
    method: "POST",
    token: workspace.token,
    body: JSON.stringify({}),
  });
  expect(rebuild.run_id).toBeTruthy();
  await expect(async () => {
    const status = await api<EventRebuildStatus>("/api/v1/events/rebuild/status", {
      token: workspace.token,
    });
    expect(status.last_success_run_id).toBe(rebuild.run_id);
    expect(status.pending).toBe(false);
  }).toPass({ timeout: 60_000 });
  let eventList: EventList = { events: [] };
  await expect(async () => {
    eventList = await api<EventList>("/api/v1/events?limit=100", {
      token: workspace.token,
    });
    expect(eventList.events?.length).toBeGreaterThan(0);
  }).toPass({ timeout: 60_000 });

  let survivor = eventList.events?.[0]?.event_id;
  if (!survivor) throw new Error("Event rebuild did not return an Event ID");
  if ((eventList.events?.length ?? 0) > 1) {
    const other = eventList.events?.[1]?.event_id;
    if (!other) throw new Error("second Event has no ID");
    await api<EventMutation>("/api/v1/events/merge", {
      method: "POST",
      token: workspace.token,
      body: JSON.stringify({ event_ids: [survivor, other], survivor_event_id: survivor }),
    });
    const redirected = await api<components["schemas"]["EventDetailDTO"]>(
      `/api/v1/events/${other}`,
      { token: workspace.token },
    );
    expect(redirected.event_id).toBe(survivor);
    expect(redirected.redirected_from).toBe(other);
  }

  let members = await api<EventAssets>(`/api/v1/events/${survivor}/assets?limit=500`, {
    token: workspace.token,
  });
  expect(members.assets?.length).toBeGreaterThanOrEqual(2);
  const splitBefore = members.assets?.[1]?.media_item_id;
  if (!splitBefore) throw new Error("second Event member has no logical media ID");
  await api<EventMutation>(`/api/v1/events/${survivor}/split`, {
    method: "POST",
    token: workspace.token,
    body: JSON.stringify({ before_media_item_id: splitBefore }),
  });
  eventList = await api<EventList>("/api/v1/events?limit=100", { token: workspace.token });
  const splitEvent = eventList.events?.find((item) => item.event_id !== survivor)?.event_id;
  if (!splitEvent) throw new Error("split did not create a second Event");
  await api<EventMutation>("/api/v1/events/merge", {
    method: "POST",
    token: workspace.token,
    body: JSON.stringify({
      event_ids: [survivor, splitEvent],
      survivor_event_id: survivor,
    }),
  });

  const title = `E2E Event ${workspace.username}`;
  await api<EventMutation>(`/api/v1/events/${survivor}`, {
    method: "PATCH",
    token: workspace.token,
    body: JSON.stringify({ title_override: title }),
  });
  await page.goto(`/collections/events/${survivor}`);
  await expect(page.getByRole("banner").getByRole("heading", { name: title })).toBeVisible();

  const share = await api<EventShare>(`/api/v1/events/${survivor}/share`, {
    method: "POST",
    token: workspace.token,
    body: JSON.stringify({ title, allow_download: false, include_originals: false }),
  });
  if (!share.token) throw new Error("Event share did not return a token");
  const before = await api<PublicShare>(`/api/v1/public/shares/${share.token}`);
  members = await api<EventAssets>(`/api/v1/events/${survivor}/assets?limit=500`, {
    token: workspace.token,
  });
  const removable = members.assets?.at(-1)?.media_item_id;
  if (!removable) throw new Error("Event has no removable member");
  await api<EventMutation>(`/api/v1/events/${survivor}/members/${removable}`, {
    method: "DELETE",
    token: workspace.token,
  });
  const after = await api<PublicShare>(`/api/v1/public/shares/${share.token}`);
  expect(after.asset_count).toBe(before.asset_count);
});
