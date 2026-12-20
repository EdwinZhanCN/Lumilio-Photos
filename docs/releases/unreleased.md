# Lumilio Photos (unreleased)

Changes since the last release. When the next release is tagged, this file is
renamed to the tag and the heading names the version.

## New

- **Shared links without originals offer web versions.** A shared link with
  **Allow download** on and **Include originals** off now lets people
  download the web version of each item, one by one or all at once as a
  ZIP: a photo as WebP, a video as MP4, an audio as MP3. An item whose web
  version is not ready yet is left out; its original is never handed out in
  its place. With **Include originals** on, downloads are the originals, as
  before.

## Fixed

- **A shared link without originals no longer hands them out in a ZIP.** With
  **Allow download** on and **Include originals** off, downloading a shared
  link as a ZIP returned the full-resolution originals with their metadata.
  Originals now leave a shared link only when it has both switches on.
- **A deactivated account is signed out cleanly.** When an administrator
  deactivates or deletes an account, its open sessions end with "Your session
  expired" instead of a server error.
- **Requests the server cannot carry out say why.** Stacking photos that
  cannot share a stack, merging an Event into one that was already merged,
  saving an album without a type, choosing an LLM provider the server does
  not support, restoring a backup that is no longer there and similar
  requests are refused with an explanation instead of an internal server
  error.
- **Another user's photos and albums are not found.** Asking for a photo,
  its file or an album that belongs to someone else answers "not found", as
  for one that does not exist, instead of "permission denied", which told
  that it existed.
- **Every LLM provider can be chosen.** Claude, Gemini, Qwen and OpenRouter
  were offered in AI settings but saving them failed; all eight providers
  are now saved.
- **A track's release date precision is saved in any letter case.** Editing
  a track with a precision such as "DAY", or a blank one, saves it as "day"
  or "unknown" instead of failing.

## Known issues

Nothing yet.

## Upgrading

- **Behind your own HTTPS reverse proxy, list the proxy as trusted.** The
  server now believes the host, scheme and client address a reverse proxy
  forwards (`Forwarded` and `X-Forwarded-*`) only from the proxies listed in
  `server.proxy.trusted_cidrs`, and ignores them from anyone else. A
  `docker-http` install behind its own HTTPS reverse proxy must list that
  proxy, or signing in is refused ("This browser origin is not trusted."):
  write the manifest again with `lumilio-server config init --profile
  docker-http --trusted-proxy <proxy address or CIDR>`, or add the address to
  `server.proxy.trusted_cidrs` in `server.toml`, then restart the server. Its
  log names the address that sent the ignored headers. Installs with
  `docker-caddy` or the bundled Caddy profile (`--profile caddy`), and installs
  reached over plain HTTP, need no change.
