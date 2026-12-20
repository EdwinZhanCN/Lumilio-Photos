// web/'s Insights figures (collections/api/useShootingStats and InsightsFlow's
// rows): each section is rows of a name, an optional qualifier and a count.
// Years come from the per-day activity of each available year, summed; one
// failed year fails the section, so a partial total never shows as complete.
import { t } from "nsh/i18n";
import { api, bounded } from "../../../lib/session";

export interface InsightRow {
  key: string;
  name: string;
  /** What qualifies the name, on a second line (the lens of a body). */
  qualifier?: string;
  value: number;
}

const FOCAL_LENGTH_ROWS = 8;
const CAMERA_LENS_LIMIT = 8;

type Bucket = { focal_length?: number; count?: number };
type Combination = { camera_model?: string; lens_model?: string; count?: number };
type Hour = { value?: number; count?: number };

export function focalRows(buckets: Bucket[]): InsightRow[] {
  return [...buckets]
    .filter((bucket) => (bucket.count ?? 0) > 0)
    .sort((a, b) => (b.count ?? 0) - (a.count ?? 0))
    .slice(0, FOCAL_LENGTH_ROWS)
    .map((bucket) => ({ key: String(bucket.focal_length), name: t("collections.insights.focalLengthValue", { value: bucket.focal_length ?? 0 }), value: bucket.count ?? 0 }));
}

export function cameraRows(combinations: Combination[]): InsightRow[] {
  const unknown = t("collections.insights.unknown");
  return combinations
    .filter((combination) => (combination.count ?? 0) > 0)
    .map((combination) => ({
      key: `${combination.camera_model}:${combination.lens_model}`,
      name: combination.camera_model || unknown,
      qualifier: combination.lens_model || unknown,
      value: combination.count ?? 0,
    }));
}

export function hourRows(hours: Hour[], language: string): InsightRow[] {
  const format = new Intl.DateTimeFormat(language, { hour: "numeric" });
  return [...hours]
    .filter((bucket) => (bucket.count ?? 0) > 0)
    .sort((a, b) => (a.value ?? 0) - (b.value ?? 0))
    .map((bucket) => ({ key: String(bucket.value), name: format.format(new Date(2000, 0, 1, bucket.value ?? 0)), value: bucket.count ?? 0 }));
}

export function yearRows(years: { year: number; count: number }[]): InsightRow[] {
  return [...years]
    .filter((entry) => entry.count > 0)
    .sort((a, b) => b.year - a.year)
    .map((entry) => ({ key: String(entry.year), name: String(entry.year), value: entry.count }));
}

const scope = (repositoryId: string | null) => (repositoryId ? { repository_id: repositoryId } : {});

async function get<T>(path: string, query: Record<string, unknown>, signal?: AbortSignal): Promise<T> {
  const { data, error } = await api.GET(path as never, { params: { query }, signal: signal && bounded(signal) } as never);
  if (error || !data) throw error ?? new Error("no data");
  return data as T;
}

// `signal` aborts a load the page no longer wants (a newer scope's replaced it).
export const loadFocal = async (repositoryId: string | null, signal?: AbortSignal) => focalRows((await get<{ data?: Bucket[] }>("/api/v1/stats/focal-length", scope(repositoryId), signal)).data ?? []);
export const loadCameras = async (repositoryId: string | null, signal?: AbortSignal) =>
  cameraRows((await get<{ data?: Combination[] }>("/api/v1/stats/camera-lens", { limit: CAMERA_LENS_LIMIT, ...scope(repositoryId) }, signal)).data ?? []);
export const loadHours = async (repositoryId: string | null, language: string, signal?: AbortSignal) =>
  hourRows((await get<{ data?: Hour[] }>("/api/v1/stats/time-distribution", { type: "hourly", ...scope(repositoryId) }, signal)).data ?? [], language);
export async function loadYears(repositoryId: string | null, signal?: AbortSignal): Promise<InsightRow[]> {
  const years = (await get<{ years?: number[] }>("/api/v1/stats/available-years", scope(repositoryId), signal)).years ?? [];
  const counts = await Promise.all(
    years.map(async (year) => ({
      year,
      count: ((await get<{ data?: { count?: number }[] }>("/api/v1/stats/daily-activity", { year, ...scope(repositoryId) }, signal)).data ?? []).reduce((sum, day) => sum + (day.count ?? 0), 0),
    })),
  );
  return yearRows(counts);
}
