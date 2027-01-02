import { createHash } from "node:crypto";
import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { mkdir, readFile, rename, rm, stat, writeFile } from "node:fs/promises";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

/**
 * Materializes the pinned Lumilio-Assets media (`assets.lock.json`) into
 * `.cache/lumilio-assets/<revision>/<profile>/`, hash-verified, for the E2E
 * seed and the specs (docs/test-assets.md). `--profile <name>` picks another
 * profile; repeated `--asset <id>` fetches only those members of it.
 */
const repositoryRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

type AssetLock = {
  schemaVersion: number;
  repository: string;
  revision: string;
  profile: string;
  manifestSha256: string;
};

type Asset = {
  id: string;
  path: string;
  sha256: string;
  bytes: number;
};

type AssetCatalog = {
  schemaVersion: number;
  assets: Asset[];
};

type AssetProfile = {
  schemaVersion: number;
  name: string;
  assets: string[];
};

type RunOptions = {
  cwd?: string;
  env?: NodeJS.ProcessEnv;
  capture?: boolean;
};

type SyncOptions = {
  lockPath: string;
  cacheRoot: string;
  profileName?: string;
} & AssetSelection;

/** Materializes only a part of the profile: these asset IDs, or every asset of at most `maxBytes`. */
type AssetSelection = {
  assetIds?: string[];
  maxBytes?: number;
};

type SyncResult = {
  target: string;
  cached: boolean;
};

function sha256(bytes: string | Uint8Array): string {
  return createHash("sha256").update(bytes).digest("hex");
}

function run(command: string, args: string[], options: RunOptions = {}): string {
  const result = spawnSync(command, args, {
    cwd: options.cwd,
    encoding: "utf8",
    env: { ...process.env, ...options.env },
    stdio: options.capture ? ["ignore", "pipe", "pipe"] : "inherit",
  });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    const details = options.capture ? `\n${result.stderr.trim()}` : "";
    throw new Error(
      `${command} ${args.join(" ")} failed with exit code ${result.status}${details}`,
    );
  }
  return options.capture ? result.stdout : "";
}

export function parseLock(raw: string): AssetLock {
  const lock = JSON.parse(raw) as AssetLock;
  if (lock.schemaVersion !== 1) throw new Error("assets.lock.json must use schemaVersion 1");
  if (!/^https:\/\/github\.com\/[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+\.git$/.test(lock.repository)) {
    throw new Error("assets.lock.json repository must be an HTTPS GitHub .git URL");
  }
  if (!/^[a-f0-9]{40}$/.test(lock.revision)) {
    throw new Error("assets.lock.json revision must be a full 40-character commit SHA");
  }
  if (!/^[a-f0-9]{64}$/.test(lock.manifestSha256)) {
    throw new Error("assets.lock.json manifestSha256 must be a lowercase SHA-256");
  }
  if (!/^[a-z0-9][a-z0-9-]*$/.test(lock.profile)) {
    throw new Error("assets.lock.json profile is invalid");
  }
  return lock;
}

export function selectProfile(
  catalog: AssetCatalog,
  profile: AssetProfile,
  profileName: string,
): Asset[] {
  if (catalog.schemaVersion !== 1 || !Array.isArray(catalog.assets)) {
    throw new Error("assets.json must contain a schemaVersion 1 assets array");
  }
  if (
    profile.schemaVersion !== 1 ||
    profile.name !== profileName ||
    !Array.isArray(profile.assets)
  ) {
    throw new Error(`profiles/${profileName}.json is invalid`);
  }

  const catalogById = new Map<string, Asset>();
  for (const asset of catalog.assets) {
    if (!asset.id || catalogById.has(asset.id))
      throw new Error(`duplicate or missing asset ID: ${asset.id}`);
    if (
      !asset.path?.startsWith("media/") ||
      path.posix.normalize(asset.path) !== asset.path ||
      ["\0", "\r", "\n", ",", "*", "?", "[", "]", "\\"].some((character) =>
        asset.path.includes(character),
      )
    ) {
      throw new Error(`invalid media path for ${asset.id}`);
    }
    if (!/^[a-f0-9]{64}$/.test(asset.sha256) || !Number.isSafeInteger(asset.bytes)) {
      throw new Error(`invalid integrity metadata for ${asset.id}`);
    }
    catalogById.set(asset.id, asset);
  }

  if (new Set(profile.assets).size !== profile.assets.length) {
    throw new Error(`profiles/${profileName}.json contains duplicate IDs`);
  }
  return profile.assets.map((id) => {
    const asset = catalogById.get(id);
    if (!asset) throw new Error(`profiles/${profileName}.json references unknown asset ${id}`);
    return asset;
  });
}

export async function validateMaterializedAssets(root: string, assets: Asset[]): Promise<void> {
  for (const asset of assets) {
    const file = path.join(root, asset.path);
    const bytes = await readFile(file);
    if ((await stat(file)).size !== asset.bytes)
      throw new Error(`byte-size mismatch for ${asset.id}`);
    if (sha256(bytes) !== asset.sha256) throw new Error(`SHA-256 mismatch for ${asset.id}`);
  }
}

/**
 * Narrows a resolved profile to an explicit asset selection. Every requested
 * ID must belong to the profile, so a selection can never reach outside the
 * pinned profile it names.
 */
export function selectAssets(assets: Asset[], assetIds: string[], profileName: string): Asset[] {
  if (new Set(assetIds).size !== assetIds.length) {
    throw new Error("asset selection contains duplicate IDs");
  }
  const byId = new Map(assets.map((asset) => [asset.id, asset]));
  return assetIds.map((id) => {
    const asset = byId.get(id);
    if (!asset) throw new Error(`asset ${id} is not in the ${profileName} profile`);
    return asset;
  });
}

/** The assets of a resolved profile that a selection asks for, by default all. */
export function narrowProfile(
  assets: Asset[],
  { assetIds, maxBytes }: AssetSelection,
  profileName: string,
): Asset[] {
  if (assetIds) return selectAssets(assets, assetIds, profileName);
  return maxBytes === undefined ? assets : assets.filter((asset) => asset.bytes <= maxBytes);
}

/**
 * Cache directory name for a sync. A selection lives beside the full profile
 * (`<profile>+selection`, `<profile>+max-<bytes>`) so a partial copy is never
 * mistaken for the whole profile by another consumer.
 */
export function cacheDirectoryName(
  profileName: string,
  { assetIds, maxBytes }: AssetSelection = {},
): string {
  if (assetIds) return `${profileName}+selection`;
  return maxBytes === undefined ? profileName : `${profileName}+max-${maxBytes}`;
}

function readGitFile(gitRoot: string, revision: string, relativePath: string): string {
  return run("git", ["show", `${revision}:${relativePath}`], { cwd: gitRoot, capture: true });
}

export function parseArguments(
  args: string[],
  fallback: string,
): { profile: string; assetIds?: string[] } {
  let profile = fallback;
  const assetIds: string[] = [];
  for (let index = 0; index < args.length; index += 1) {
    const argument = args[index];
    if (argument === "--") continue;
    if (argument.startsWith("--profile=")) profile = argument.slice("--profile=".length);
    else if (argument === "--profile") {
      const value = args[++index];
      if (!value) throw new Error("--profile requires a value");
      profile = value;
    } else if (argument.startsWith("--asset=")) assetIds.push(argument.slice("--asset=".length));
    else if (argument === "--asset") {
      const value = args[++index];
      if (!value) throw new Error("--asset requires a value");
      assetIds.push(value);
    } else throw new Error(`unknown argument: ${argument}`);
  }
  if (!/^[a-z0-9][a-z0-9-]*$/.test(profile ?? "")) throw new Error("profile is invalid");
  if (assetIds.some((id) => !/^[a-z0-9][a-z0-9-]*$/.test(id))) {
    throw new Error("asset ID is invalid");
  }
  return assetIds.length > 0 ? { profile, assetIds } : { profile };
}

async function validateCache(
  target: string,
  lock: AssetLock,
  profileName: string,
  selection: AssetSelection,
): Promise<boolean> {
  const metadataPath = path.join(target, ".lumilio-assets-sync.json");
  if (!existsSync(metadataPath)) return false;
  const metadata = JSON.parse(await readFile(metadataPath, "utf8")) as Partial<AssetLock> & {
    assets?: string[];
  };
  if (
    metadata.revision !== lock.revision ||
    metadata.profile !== profileName ||
    metadata.manifestSha256 !== lock.manifestSha256
  ) {
    return false;
  }
  const manifestBytes = await readFile(path.join(target, "assets.json"));
  if (sha256(manifestBytes) !== lock.manifestSha256) return false;
  const catalog = JSON.parse(manifestBytes.toString("utf8")) as AssetCatalog;
  const profile = JSON.parse(
    await readFile(path.join(target, `profiles/${profileName}.json`), "utf8"),
  ) as AssetProfile;
  const profileAssets = selectProfile(catalog, profile, profileName);
  const assets = narrowProfile(profileAssets, selection, profileName);
  if (JSON.stringify(metadata.assets) !== JSON.stringify(assets.map((asset) => asset.id))) {
    return false;
  }
  await validateMaterializedAssets(target, assets);
  return true;
}

export async function syncAssets({
  lockPath,
  cacheRoot,
  profileName,
  ...selection
}: SyncOptions): Promise<SyncResult> {
  const lock = parseLock(await readFile(lockPath, "utf8"));
  const selectedProfile = profileName ?? lock.profile;
  if (!/^[a-z0-9][a-z0-9-]*$/.test(selectedProfile)) throw new Error("profile is invalid");

  const target = path.join(cacheRoot, lock.revision, cacheDirectoryName(selectedProfile, selection));
  try {
    if (await validateCache(target, lock, selectedProfile, selection)) {
      return { target, cached: true };
    }
  } catch {
    // Invalid or incomplete caches are replaced atomically below.
  }

  await mkdir(path.dirname(target), { recursive: true });
  const temporary = `${target}.tmp-${process.pid}-${Date.now()}`;
  await rm(temporary, { recursive: true, force: true });
  await mkdir(temporary, { recursive: true });

  try {
    run("git", ["init", "--quiet"], { cwd: temporary });
    run("git", ["remote", "add", "origin", lock.repository], { cwd: temporary });
    run("git", ["fetch", "--quiet", "--depth=1", "origin", lock.revision], {
      cwd: temporary,
      env: { GIT_LFS_SKIP_SMUDGE: "1" },
    });

    const manifestRaw = readGitFile(temporary, "FETCH_HEAD", "assets.json");
    if (sha256(manifestRaw) !== lock.manifestSha256) {
      throw new Error("assets.json does not match assets.lock.json manifestSha256");
    }
    const profileRaw = readGitFile(temporary, "FETCH_HEAD", `profiles/${selectedProfile}.json`);
    const catalog = JSON.parse(manifestRaw) as AssetCatalog;
    const profile = JSON.parse(profileRaw) as AssetProfile;
    const profileAssets = selectProfile(catalog, profile, selectedProfile);
    const assets = narrowProfile(profileAssets, selection, selectedProfile);

    run("git", ["sparse-checkout", "init", "--no-cone"], { cwd: temporary });
    const sparsePatterns = [
      "/assets.json",
      `/profiles/${selectedProfile}.json`,
      ...assets.map((asset) => `/${asset.path}`),
    ];
    await writeFile(
      path.join(temporary, ".git/info/sparse-checkout"),
      `${sparsePatterns.join("\n")}\n`,
    );
    run("git", ["checkout", "--quiet", "--detach", "FETCH_HEAD"], {
      cwd: temporary,
      env: { GIT_LFS_SKIP_SMUDGE: "1" },
    });
    run(
      "git",
      ["lfs", "pull", "--include", assets.map((asset) => asset.path).join(","), "--exclude", ""],
      {
        cwd: temporary,
      },
    );
    await validateMaterializedAssets(temporary, assets);
    await writeFile(
      path.join(temporary, ".lumilio-assets-sync.json"),
      `${JSON.stringify(
        {
          schemaVersion: 1,
          repository: lock.repository,
          revision: lock.revision,
          profile: selectedProfile,
          manifestSha256: lock.manifestSha256,
          assets: assets.map((asset) => asset.id),
        },
        null,
        2,
      )}\n`,
    );

    // Git LFS keeps a second copy of every file in there.
    await rm(path.join(temporary, ".git"), { recursive: true, force: true });
    await rm(target, { recursive: true, force: true });
    await rename(temporary, target);
    return { target, cached: false };
  } catch (error) {
    await rm(temporary, { recursive: true, force: true });
    throw error;
  }
}

async function main() {
  const lockPath = path.join(repositoryRoot, "assets.lock.json");
  const lock = parseLock(await readFile(lockPath, "utf8"));
  const { profile: profileName, assetIds } = parseArguments(process.argv.slice(2), lock.profile);
  const result = await syncAssets({
    lockPath,
    cacheRoot: path.join(repositoryRoot, ".cache/lumilio-assets"),
    profileName,
    assetIds,
  });
  const scope = assetIds ? `${assetIds.length} selected ${profileName}` : profileName;
  console.log(
    `${result.cached ? "Verified cached" : "Synchronized"} ${scope} assets at ${result.target}`,
  );
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch((error) => {
    console.error(error instanceof Error ? error.message : error);
    process.exitCode = 1;
  });
}
