// Ported from web/e2e/specs/video-semantic-regression.spec.ts for frontend/
// (PROBE_ML=1: fakelumen replays the recorded video frame and text
// embeddings of the pinned videos, fetched by fetch-assets.mjs). The flow and
// checks are the frozen test's. Parity change: the top bar's search field is
// a textbox (nsh renders no type=search input, so no searchbox role).
import { randomUUID } from "node:crypto";
import { readFileSync } from "node:fs";
import process from "node:process";
import { expect, test } from "../fixtures/test";
import { GalleryPage } from "../pages/gallery.page";
import { LoginPage } from "../pages/login.page";
import { api, baseURL } from "../support/api";
import { t } from "../support/i18n";
import type { components } from "../../../../web/src/lib/http-commons/schema.d.ts";
import {
  profileAsset,
  VIDEO_REGRESSION_ASSETS,
  VIDEO_REGRESSION_DISABLED_ASSET,
  VIDEO_REGRESSION_PHOTO_ASSET,
  VIDEO_REGRESSION_PROFILE,
} from "../support/assets";

type Asset = components["schemas"]["AssetDTO"];

// Derived from the generated OpenAPI types rather than hand-written, so a
// browse-contract change breaks the build instead of failing at runtime.
type QueryResponse = components["schemas"]["QueryAssetsResponseDTO"];
type SearchResponse = components["schemas"]["SearchAssetsResponseDTO"];
type BrowseItem = components["schemas"]["BrowseItemDTO"];

/** Browse rows are logical media items; the file lives on the primary asset. */
function primaryAssets(items: BrowseItem[]): Asset[] {
  return items
    .map((item) => item.media_item?.primary_asset)
    .filter((asset): asset is Asset => Boolean(asset?.asset_id));
}

type Repository = {
  id: string;
  name: string;
};

type CreateRepositoryResponse = components["schemas"]["CreateRepositoryResponseDTO"];
type RebuildResponse = components["schemas"]["RebuildAssetIndexesResponseDTO"];
type RebuildStatus = components["schemas"]["AssetIndexingRebuildStatusDTO"];

type IndexingTaskStats = {
  indexed_count: number;
  queued_jobs: number;
  total_count: number;
};

type IndexingStats = {
  photo_total: number;
  video_total: number;
  reindex_jobs: number;
  tasks: {
    semantic: IndexingTaskStats;
    video_semantic: IndexingTaskStats;
  };
};

type MLSettings = {
  semantic_enabled: boolean;
  bioclip_enabled: boolean;
  ocr_enabled: boolean;
  face_enabled: boolean;
  video_semantic_enabled: boolean;
  video_max_frames: number;
  video_long_threshold_seconds: number;
  video_scene_threshold: number;
};

type SystemSettings = {
  ml: MLSettings;
};

const frameCap = 2;

async function createRepository(token: string, name: string): Promise<Repository> {
  const { repository } = await api<CreateRepositoryResponse>("/api/v1/storage/repositories", {
    method: "POST",
    token,
    body: JSON.stringify({
      name,
      directory_name: name,
      storage_strategy: "flat",
    }),
  });
  if (!repository?.id || !repository.name) {
    throw new Error(`repository creation for ${name} did not return id and name`);
  }
  return { id: repository.id, name: repository.name };
}

async function removeRepository(token: string, repository: Repository) {
  await expect
    .poll(
      async () => {
        try {
          await api(`/api/v1/storage/repositories/${repository.id}/detach`, {
            method: "POST",
            token,
            body: JSON.stringify({ confirmation_name: repository.name }),
          });
          return true;
        } catch {
          return false;
        }
      },
      {
        message: `${repository.name} should become removable`,
        timeout: 30_000,
        intervals: [500, 1_000, 2_000],
      },
    )
    .toBe(true);
}

async function uploadAsset(
  token: string,
  repositoryID: string,
  source: string,
  filename: string,
  mimeType: string,
) {
  const form = new FormData();
  form.append("repository_id", repositoryID);
  form.append(
    "file",
    new Blob([new Uint8Array(readFileSync(source))], { type: mimeType }),
    filename,
  );
  const response = await fetch(`${baseURL}/api/v1/assets`, {
    method: "POST",
    headers: { authorization: `Bearer ${token}` },
    body: form,
  });
  const body: unknown = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw new Error(`POST /api/v1/assets: ${response.status} ${JSON.stringify(body)}`);
  }
}

async function findAsset(
  token: string,
  repositoryID: string,
  filename: string,
): Promise<Asset | undefined> {
  const response = await api<QueryResponse>("/api/v1/assets/list", {
    method: "POST",
    token,
    body: JSON.stringify({
      query: filename,
      search_type: "filename",
      filter: { repository_id: repositoryID },
      pagination: { limit: 50, offset: 0 },
      stack_mode: "expanded",
    }),
  });
  return primaryAssets(response.items ?? []).find((asset) => asset.original_filename === filename);
}

async function waitForAsset(token: string, repositoryID: string, filename: string): Promise<Asset> {
  let matched: Asset | undefined;
  await expect
    .poll(
      async () => {
        matched = await findAsset(token, repositoryID, filename);
        return matched?.asset_id;
      },
      {
        message: `${filename} should finish ingest and appear in browse`,
        timeout: 120_000,
        intervals: [500, 1_000, 2_000],
      },
    )
    .toBeTruthy();
  return matched as Asset;
}

function getIndexingStats(token: string, repositoryID: string) {
  return api<IndexingStats>(
    `/api/v1/assets/indexing/stats?repository_id=${encodeURIComponent(repositoryID)}`,
    { token },
  );
}

async function waitForIndexingCoverage(
  token: string,
  repositoryID: string,
  expectedPhotos: number,
  expectedVideos: number,
) {
  await expect
    .poll(
      async () => {
        const stats = await getIndexingStats(token, repositoryID);
        return {
          photoIndexed: stats.tasks.semantic.indexed_count,
          photoTotal: stats.photo_total,
          videoIndexed: stats.tasks.video_semantic.indexed_count,
          videoTotal: stats.video_total,
        };
      },
      {
        message: "semantic indexing coverage should reach the repository totals",
        timeout: 180_000,
        intervals: [500, 1_000, 2_000],
      },
    )
    .toEqual({
      photoIndexed: expectedPhotos,
      photoTotal: expectedPhotos,
      videoIndexed: expectedVideos,
      videoTotal: expectedVideos,
    });
}

/**
 * Rebuilds are asynchronous: the POST only records a receipt, and a semantic
 * reset deletes vectors later, when the scheduler applies the first page.
 * Coverage read before that still counts the previous run's vectors, so it is
 * not completion. The receipt completes only after every page was requested
 * and every enrichment stage it requested was applied.
 */
async function queueRebuild(token: string, body: Record<string, unknown>) {
  const response = await api<RebuildResponse>("/api/v1/assets/indexing/rebuild", {
    method: "POST",
    token,
    body: JSON.stringify(body),
  });
  expect(response.status).toBe("queued");
  expect(response.receipt_id).toBeTruthy();
  let receipt: RebuildStatus | undefined;
  await expect
    .poll(
      async () => {
        receipt = await api<RebuildStatus>(
          `/api/v1/assets/indexing/rebuild/${encodeURIComponent(response.receipt_id ?? "")}`,
          { token },
        );
        return receipt.state;
      },
      {
        message: "the rebuild receipt should settle",
        timeout: 180_000,
        intervals: [500, 1_000, 2_000],
      },
    )
    .not.toBe("pending");
  expect(receipt).toMatchObject({ state: "completed" });
  return response;
}

async function waitForDisabledVideoCoverage(token: string, repositoryID: string) {
  await expect
    .poll(
      async () => {
        const stats = await getIndexingStats(token, repositoryID);
        return {
          indexed: stats.tasks.video_semantic.indexed_count,
          total: stats.video_total,
        };
      },
      {
        message: "the AI-disabled video should stay intentionally unindexed",
        timeout: 120_000,
        intervals: [500, 1_000, 2_000],
      },
    )
    .toEqual({ indexed: 0, total: 1 });
}

async function waitForWebVideo(token: string, assetID: string) {
  await expect
    .poll(
      async () => {
        const response = await fetch(`${baseURL}/api/v1/assets/${assetID}/video/web`, {
          method: "HEAD",
          headers: { authorization: `Bearer ${token}` },
        });
        return response.status;
      },
      {
        message: "the AI-disabled video should still produce a playable web rendition",
        timeout: 120_000,
        intervals: [500, 1_000, 2_000],
      },
    )
    .toBe(200);
}

test("@video-regression pinned videos cover semantic indexing lifecycle", async ({
  page,
  workspace,
}, testInfo) => {
  test.setTimeout(600_000);

  const originalSettings = await api<SystemSettings>("/api/v1/settings/system", {
    token: workspace.token,
  });
  const runLabel = `${testInfo.retry}-${randomUUID()}`;
  const repository = await createRepository(
    workspace.token,
    `Video Semantic Regression ${runLabel}`,
  );
  const disabledRepository = await createRepository(
    workspace.token,
    `Video Semantic Disabled Regression ${runLabel}`,
  );

  try {
    await api<SystemSettings>("/api/v1/settings/system", {
      method: "PATCH",
      token: workspace.token,
      body: JSON.stringify({
        ml: {
          semantic_enabled: true,
          video_semantic_enabled: true,
          video_max_frames: frameCap,
        },
      }),
    });
    const photoFilename = "video-regression-photo.jpg";
    const photoStartedAt = Date.now();
    await uploadAsset(
      workspace.token,
      repository.id,
      profileAsset(VIDEO_REGRESSION_PROFILE, VIDEO_REGRESSION_PHOTO_ASSET),
      photoFilename,
      "image/jpeg",
    );
    await waitForAsset(workspace.token, repository.id, photoFilename);
    await waitForIndexingCoverage(workspace.token, repository.id, 1, 0);
    const photoIndexedMs = Date.now() - photoStartedAt;

    const timings: { filename: string; indexed_ms: number }[] = [];
    const videos: Asset[] = [];
    for (const [index, fixtureID] of VIDEO_REGRESSION_ASSETS.entries()) {
      const filename = `video-regression-${index + 1}.mp4`;
      const startedAt = Date.now();
      await uploadAsset(
        workspace.token,
        repository.id,
        profileAsset(VIDEO_REGRESSION_PROFILE, fixtureID),
        filename,
        "video/mp4",
      );
      const asset = await waitForAsset(workspace.token, repository.id, filename);
      videos.push(asset);
      await waitForIndexingCoverage(workspace.token, repository.id, 1, index + 1);

      timings.push({ filename, indexed_ms: Date.now() - startedAt });
    }

    await test.step("photo and videos coexist in semantic text search", async () => {
      const response = await api<SearchResponse>("/api/v1/assets/search", {
        method: "POST",
        token: workspace.token,
        body: JSON.stringify({
          query: "deterministic mixed media",
          filter: { repository_id: repository.id },
          pagination: { limit: 50, offset: 0 },
          enhancement_mode: "auto",
          top_results_limit: 50,
          // No stack_mode: search results are always flat by media item, and
          // the endpoint rejects the field outright.
        }),
      });
      const assets = primaryAssets([
        ...(response.top_items ?? []),
        ...(response.result_items ?? []),
      ]);
      expect(
        assets.some((asset) => asset.original_filename === photoFilename && asset.type === "PHOTO"),
      ).toBe(true);
      expect(
        assets.some(
          (asset) =>
            asset.original_filename.startsWith("video-regression-") && asset.type === "VIDEO",
        ),
      ).toBe(true);
    });

    // Coverage is read only after the rebuild's own receipt completes; before
    // that, it can still count vectors from the previous run (a reset deletes
    // them only when the scheduler applies its first page).
    await test.step("video semantic backfill completes with repository coverage", async () => {
      const response = await queueRebuild(workspace.token, {
        repository_id: repository.id,
        tasks: ["video_semantic"],
        limit: 50,
        missing_only: false,
      });
      expect(response.requested_tasks).toContain("video_semantic");
      await waitForIndexingCoverage(workspace.token, repository.id, 1, videos.length);
    });

    await test.step("semantic reset refills photo and video indexes", async () => {
      const response = await queueRebuild(workspace.token, {
        tasks: ["semantic"],
        limit: 50,
        missing_only: false,
        reset_semantic: true,
      });
      expect(response.requested_tasks).toContain("semantic");
      await waitForIndexingCoverage(workspace.token, repository.id, 1, videos.length);
    });

    await test.step("selective retry accepts video enrichment and returns a receipt", async () => {
      const response = await api<{ status: string; receipt_id: string }>(
        `/api/v1/assets/${videos[0].asset_id}/reprocess`,
        {
          method: "POST",
          token: workspace.token,
          body: JSON.stringify({ tasks: ["enrich"] }),
        },
      );
      expect(response.status).toBe("queued");
      expect(response.receipt_id).toBeTruthy();
    });

    await test.step("best matching video frame opens at its timestamp", async () => {
      const expectedVideo = videos[0];
      const expectedFilename = timings[0].filename;
      let matchedItem: BrowseItem | undefined;
      await expect
        .poll(
          async () => {
            const response = await api<SearchResponse>("/api/v1/assets/search", {
              method: "POST",
              token: workspace.token,
              body: JSON.stringify({
                query: "ocean waves",
                filter: { repository_id: repository.id },
                pagination: { limit: 20, offset: 0 },
                enhancement_mode: "auto",
                top_results_limit: 20,
              }),
            });
            matchedItem = [...(response.top_items ?? []), ...(response.result_items ?? [])].find(
              (item) => item.media_item?.primary_asset?.asset_id === expectedVideo.asset_id,
            );
            return matchedItem?.best_ts_ms ?? 0;
          },
          {
            message: "video frame embeddings should become searchable",
            timeout: 120_000,
            intervals: [500, 1_000, 2_000],
          },
        )
        .toBeGreaterThan(0);

      const bestTsMs = matchedItem?.best_ts_ms;
      expect(bestTsMs).toBeTruthy();

      await new LoginPage(page).signIn(workspace.username, workspace.password);
      await new GalleryPage(page).scopeTo(repository.name);
      const uiSearchCompleted = page.waitForResponse(
        (response) =>
          new URL(response.url()).pathname === "/api/v1/assets/search" &&
          response.request().method() === "POST" &&
          response.ok(),
        { timeout: 30_000 },
      );
      // Search is the top bar's one field; submitting opens Assets with the query in the URL.
      const searchField = page.getByRole("textbox", { name: t("shell.search.assets") });
      await searchField.fill("ocean waves");
      await searchField.press("Enter");
      await uiSearchCompleted;
      await expect(page.getByLabel(new RegExp(expectedFilename, "i"))).toBeVisible({
        timeout: 30_000,
      });
      await page.getByLabel(new RegExp(expectedFilename, "i")).click();

      await expect.poll(() => new URL(page.url()).searchParams.get("t_ms")).toBe(String(bestTsMs));
      await expect(page).toHaveURL(new RegExp(`/assets/${expectedVideo.asset_id}`));

      const video = page
        .getByRole("region", { name: new RegExp(`Video Player - ${expectedFilename}`, "i") })
        .locator("video");
      await expect(video).toBeVisible({ timeout: 30_000 });
      await expect
        .poll(
          async () =>
            video.evaluate(
              (element, expectedSeconds) =>
                Math.abs((element as HTMLVideoElement).currentTime - expectedSeconds) < 0.5,
              (bestTsMs ?? 0) / 1_000,
            ),
          { timeout: 30_000 },
        )
        .toBe(true);
    });

    await test.step("disabled ML preserves video ingest, browse, and playback", async () => {
      await api<SystemSettings>("/api/v1/settings/system", {
        method: "PATCH",
        token: workspace.token,
        body: JSON.stringify({
          ml: {
            semantic_enabled: false,
            bioclip_enabled: false,
            ocr_enabled: false,
            face_enabled: false,
            video_semantic_enabled: false,
          },
        }),
      });

      const filename = "video-regression-ai-disabled.mp4";
      await uploadAsset(
        workspace.token,
        disabledRepository.id,
        // This must not reuse one of the videos indexed above: exact-content
        // deduplication can legitimately reuse or reject the existing asset,
        // which would not exercise a fresh capability-disabled ingest.
        profileAsset(VIDEO_REGRESSION_PROFILE, VIDEO_REGRESSION_DISABLED_ASSET),
        filename,
        "video/mp4",
      );
      const asset = await waitForAsset(workspace.token, disabledRepository.id, filename);
      expect(asset.type).toBe("VIDEO");
      await waitForWebVideo(workspace.token, asset.asset_id);
      await waitForDisabledVideoCoverage(workspace.token, disabledRepository.id);

      await new GalleryPage(page).scopeTo(disabledRepository.name);
      const disabledVideoTile = page.getByLabel(new RegExp(filename, "i"));
      await expect(disabledVideoTile).toBeVisible({ timeout: 30_000 });
      await disabledVideoTile.click();
      const video = page.getByRole("region", { name: new RegExp(filename, "i") }).locator("video");
      await expect(video).toBeVisible({ timeout: 30_000 });
      await expect
        .poll(() => video.evaluate((element) => (element as HTMLVideoElement).readyState))
        .toBeGreaterThanOrEqual(1);
    });

    console.log(
      `LUMILIO_VIDEO_SEMANTIC_BASELINE ${JSON.stringify({
        kind: "cpu_ffmpeg_pipeline_with_deterministic_lumen",
        platform: process.platform,
        arch: process.arch,
        photo_indexed_ms: photoIndexedMs,
        videos: timings,
      })}`,
    );
  } finally {
    await api<SystemSettings>("/api/v1/settings/system", {
      method: "PATCH",
      token: workspace.token,
      body: JSON.stringify({ ml: originalSettings.ml }),
    });
    await removeRepository(workspace.token, disabledRepository);
    await removeRepository(workspace.token, repository);
  }
});
