import { formatBytes } from "@/lib/utils/formatters";

/** A size a person can read at a glance: one decimal below 100 of its unit, none above. */
export function formatTransferSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return formatBytes(0);
  const unit = Math.floor(Math.log(bytes) / Math.log(1024));
  const value = bytes / 1024 ** unit;
  return formatBytes(bytes, value >= 100 ? 0 : 1);
}

export type Duration = { unit: "seconds" | "minutes" | "hours"; value: number };

/** A finished transfer's length, in the largest unit that keeps it exact enough to read. */
export function describeDuration(milliseconds: number): Duration {
  const seconds = Math.max(1, Math.round(milliseconds / 1000));
  if (seconds < 60) return { unit: "seconds", value: seconds };
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return { unit: "minutes", value: minutes };
  return { unit: "hours", value: Math.round(minutes / 60) };
}
