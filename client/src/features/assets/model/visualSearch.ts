// web/'s visualSearch.ts (search by image), the parts the picker needs: the
// accepted types and the check a picked file passes. Copied (contract 1).
const SEARCH_BY_IMAGE_EXTENSIONS = [
  ".jpg",
  ".jpeg",
  ".png",
  ".webp",
  ".gif",
  ".bmp",
  ".tiff",
  ".tif",
  ".heic",
  ".heif",
  ".avif",
  ".jxl",
  ".cr2",
  ".cr3",
  ".nef",
  ".arw",
  ".dng",
  ".orf",
  ".rw2",
  ".pef",
  ".raf",
  ".mrw",
  ".srw",
  ".rwl",
  ".x3f",
] as const;

export const SEARCH_BY_IMAGE_ACCEPT = ["image/*", ...SEARCH_BY_IMAGE_EXTENSIONS].join(",");

export function isSearchByImageFile(file: { name: string; type: string }): boolean {
  if (file.type.startsWith("image/")) return true;
  const dot = file.name.lastIndexOf(".");
  if (dot < 0) return false;
  return (SEARCH_BY_IMAGE_EXTENSIONS as readonly string[]).includes(file.name.slice(dot).toLowerCase());
}
