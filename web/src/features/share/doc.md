# Share

Share owns revocable, time-limited public links for asset snapshots, albums,
and people. Owner-facing creation and management stay inside the
authenticated app, while the public viewer is deliberately outside the
gated route tree.

## State

Share state is server-owned and read through [useShareLinks](./api/useShareLinks.ts) or
[usePublicShareView](./api/usePublicShareView.ts); the feature has no Context, Zustand store, or
browser persistence. The public token and optional asset id live in the URL,
making direct links and browser navigation authoritative.

The raw share token exists only in [ShareLinkCreateModal](./flows/create/ShareLinkCreateModal.tsx)'s local
success state. Source-specific wrappers such as [CreateShareLinkModal](./flows/create/CreateShareLinkModal.tsx)
supply snapshot creation while sharing one form and result surface. The
server stores an HMAC, so an existing link cannot reveal its URL again; a
lost link must be revoked and recreated.

## Flows

```mermaid
flowchart LR
    GALLERY["Authenticated galleries"] --> CREATE["CreateShareLinkModal"]
    CREATE --> API["Share API"]
    OWNER["SharedLinks"] --> API
    API --> TOKEN["One-time raw token"]
    ROUTE["/s/:token/:assetId?"] --> PUBLIC["PublicShare"]
    PUBLIC --> GRID["PublicShareGrid"]
    GRID --> LIGHTBOX["PublicShareLightbox"]
```

[createShareSelectedBulkAction](./flows/create/shareBulkAction.tsx) supplies the reusable “Share selected”
action for multi-select galleries. Album and person pages can instead ask the
server to resolve a collection snapshot, avoiding a large client-side asset
id list. [SharedLinks](./flows/manage/SharedLinksFlow.tsx) owns revoke, extend, and delete operations.

[PublicShare](./flows/public/PublicShareFlow.tsx) uses only token-scoped public endpoints. It renders
[PublicShareGrid](./flows/public/PublicShareGrid.tsx) and [PublicShareLightbox](./flows/public/PublicShareLightbox.tsx) without passing
recipients through authentication or first-run setup.

## Pages

Shared links is a Ledger: state filters with counts above one group of rows
(what is shared, kind, asset count, expiry, a state badge only when a link
is expired or revoked), Extend and Revoke or Delete in the row's overflow
menu, and a danger confirmation that names the link. The Server keeps only
an HMAC of each token, so an existing link's address cannot be read back:
the Link column and the Copy action appear only when
`shareLinkAddress` can supply one, which it cannot today, and the page says
so in one sentence. The public share is a Table: title, asset count,
Download, a justified grid with 2 px gaps and square corners, and the
colour-fan mark in the footer. Its lightbox is a black Workbench with one
top bar. An expired, revoked, or unknown token reads as one sentence,
because the Server answers all three with 404. The public page follows the
visitor's system theme through the app-wide theme effects.

## Data

The public API returns a minimal asset shape without owner, storage-path, or
filename fields. The public viewer therefore has purpose-built components
instead of widening authenticated gallery types or fabricating private
fields. [shareUrls](./model/shareUrls.ts) builds token-scoped media URLs without the
authenticated media-token query parameter.

Creation and management use `/api/v1/share-links`; public reads use
`/api/v1/public/shares/{token}`. The feature's narrow public entry exposes
creation helpers to authenticated galleries while keeping public-viewer
internals private.
