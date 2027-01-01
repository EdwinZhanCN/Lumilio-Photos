// Copied from web/'s collections/flows/duplicates/candidateFacts (contract 1):
// the facts a person compares between a set's candidates, and which of them
// differ. A fact the API did not provide is `null`.
import { formatBytes } from "../../../lib/format";

export type CandidateFactKey = "resolution" | "size" | "format" | "date" | "repository" | "path";

export interface DuplicateMember {
  asset?: {
    asset_id?: string;
    original_filename?: string;
    width?: number;
    height?: number;
    mime_type?: string;
    taken_time?: string;
    upload_time?: string;
    file_size?: number;
  };
  file_size?: number;
  role?: "keeper" | "duplicate" | "candidate";
  path?: string;
}

export interface CandidateFacts {
  resolution: string | null;
  size: string | null;
  /** An upper-case format name such as JPEG, for a neutral badge. */
  format: string | null;
  date: Date | null;
  repository: string | null;
  /** Where the file is, from the Repository's root. */
  path: string | null;
}

/** A readable format name from a MIME type: `image/jpeg` is JPEG, `image/x-canon-cr2` is CR2. */
export function formatFromMime(mimeType?: string): string | null {
  if (!mimeType) return null;
  const subtype = mimeType.split("/")[1];
  if (!subtype) return null;
  return subtype.replace(/^x-(?:[a-z]+-)?/, "").toUpperCase();
}

export function candidateFacts(member: DuplicateMember, repositoryName: string | null): CandidateFacts {
  const asset = member.asset;
  const width = asset?.width;
  const height = asset?.height;
  const size = member.file_size ?? asset?.file_size;
  const when = asset?.taken_time ?? asset?.upload_time;
  const date = when ? new Date(when) : null;
  return {
    resolution: width && height ? `${width} × ${height}` : null,
    size: typeof size === "number" && size > 0 ? formatBytes(size, 1) : null,
    format: formatFromMime(asset?.mime_type),
    date: date && !Number.isNaN(date.getTime()) ? date : null,
    repository: repositoryName,
    path: member.path || null,
  };
}

const comparable = (facts: CandidateFacts, key: CandidateFactKey): string => (key === "date" ? (facts.date ? facts.date.toISOString() : "") : (facts[key] ?? ""));

/** The facts whose value is not the same on every candidate of a set. */
export function differingFacts(all: CandidateFacts[]): Set<CandidateFactKey> {
  const keys: CandidateFactKey[] = ["resolution", "size", "format", "date", "repository", "path"];
  const differing = new Set<CandidateFactKey>();
  for (const key of keys) {
    const values = new Set(all.map((facts) => comparable(facts, key)));
    if (values.size > 1) differing.add(key);
  }
  return differing;
}
