// web/'s tagKey.ts and folderKey.ts (contract 1): a tag (name and source) and
// a folder (Repository and path) packed into one URL-safe base64 segment of
// their JSON. web/ encodes through btoa/escape; QuickJS has neither, so the
// UTF-8 and base64url steps are written out here. The keys are the same.
const ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";

function utf8(text: string): number[] {
  const bytes: number[] = [];
  for (const char of text) {
    const code = char.codePointAt(0)!;
    if (code < 0x80) bytes.push(code);
    else if (code < 0x800) bytes.push(0xc0 | (code >> 6), 0x80 | (code & 63));
    else if (code < 0x10000) bytes.push(0xe0 | (code >> 12), 0x80 | ((code >> 6) & 63), 0x80 | (code & 63));
    else bytes.push(0xf0 | (code >> 18), 0x80 | ((code >> 12) & 63), 0x80 | ((code >> 6) & 63), 0x80 | (code & 63));
  }
  return bytes;
}

function fromUtf8(bytes: number[]): string {
  let out = "";
  for (let i = 0; i < bytes.length; ) {
    const b = bytes[i]!;
    const extra = b < 0x80 ? 0 : b >= 0xf0 ? 3 : b >= 0xe0 ? 2 : b >= 0xc0 ? 1 : -1;
    if (extra < 0 || i + extra >= bytes.length + (extra === 0 ? 1 : 0)) throw new Error("bad utf-8");
    let code = extra === 0 ? b : b & (0x3f >> extra);
    for (let k = 1; k <= extra; k++) {
      const next = bytes[i + k];
      if (next === undefined || (next & 0xc0) !== 0x80) throw new Error("bad utf-8");
      code = (code << 6) | (next & 63);
    }
    out += String.fromCodePoint(code);
    i += extra + 1;
  }
  return out;
}

export function toBase64Url(text: string): string {
  const bytes = utf8(text);
  let out = "";
  for (let i = 0; i < bytes.length; i += 3) {
    const [a, b, c] = [bytes[i]!, bytes[i + 1], bytes[i + 2]];
    const n = (a << 16) | ((b ?? 0) << 8) | (c ?? 0);
    out += ALPHABET[(n >> 18) & 63]! + ALPHABET[(n >> 12) & 63]!;
    if (b !== undefined) out += ALPHABET[(n >> 6) & 63]!;
    if (c !== undefined) out += ALPHABET[n & 63]!;
  }
  return out;
}

export function fromBase64Url(input: string): string {
  // Standard base64 is read too, as web/'s decoder maps it.
  const clean = input.replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  const bytes: number[] = [];
  let buffer = 0;
  let bits = 0;
  for (const char of clean) {
    const value = ALPHABET.indexOf(char);
    if (value < 0) throw new Error("bad base64");
    buffer = (buffer << 6) | value;
    bits += 6;
    if (bits >= 8) {
      bits -= 8;
      bytes.push((buffer >> bits) & 0xff);
    }
  }
  return fromUtf8(bytes);
}

export interface TagIdentity {
  tagName: string;
  source: string;
}

export function encodeTagKey({ tagName, source }: TagIdentity): string {
  return toBase64Url(JSON.stringify({ n: tagName, s: source }));
}

export function decodeTagKey(key: string | undefined): TagIdentity | null {
  if (!key) return null;
  try {
    const parsed = JSON.parse(fromBase64Url(key)) as { n?: string; s?: string };
    if (!parsed.n) return null;
    return { tagName: parsed.n, source: parsed.s ?? "" };
  } catch {
    return null;
  }
}

export interface FolderIdentity {
  repositoryId: string;
  folderPath: string;
}

export function encodeFolderKey({ repositoryId, folderPath }: FolderIdentity): string {
  return toBase64Url(JSON.stringify({ r: repositoryId, p: folderPath }));
}

export function decodeFolderKey(key: string | undefined): FolderIdentity | null {
  if (!key) return null;
  try {
    const parsed = JSON.parse(fromBase64Url(key)) as { r?: string; p?: string };
    if (!parsed.r) return null;
    return { repositoryId: parsed.r, folderPath: parsed.p ?? "" };
  } catch {
    return null;
  }
}
