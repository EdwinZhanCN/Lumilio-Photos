---
name: lumilio-frontend-i18n
description: Use when adding or changing any user-facing string in web/, or
  when defining, changing, reviewing, or applying canonical product terminology
  in UI, Desktop, CLI, docs, READMEs, release notes, or deployment tools —
  consult or update the terminology registry first, then extract/fill i18n and
  update the terminology gates.
---

# Frontend i18n And Product Terminology

Every user-facing string literal in `web/` goes through the i18n layer. The
extractor owns the key structure of `web/src/locales/{en,zh}/translation.json`;
hand edits to structure are overwritten or drift. Never manually add keys,
restructure nesting, or delete keys.

Canonical product terms apply everywhere a human reads them: Web UI, Desktop
UI, CLI TUI, `site/docs`, READMEs, release notes, and deployment tools.

## Canonical terminology registry

This table is the single registry for product terminology. Consult it before
writing human-facing text. Add or change a row here before introducing a new
product-term convention anywhere else. Keep each row's stable key, exact
bilingual labels, boundary definition, and forbidden synonyms together.

| Key | English | Simplified Chinese | Boundary definition | Never use as a synonym |
| --- | --- | --- | --- | --- |
| `storage-location` | `Storage Location` | `存储位置` | A host-authorized parent storage identity marked by `.lumilioroot`. It may contain zero or more direct-child Repositories; its path and display name are not its identity. | `Storage Root`, `Repository Root`; `存储根`, `存储根目录`, `资源库根` |
| `default-storage-location` | `Default Storage Location` | `默认存储位置` | The instance's single non-removable Storage Location registered from `storage.path`. Startup creates or validates its marker but does not create a Repository. | `Default Storage Root`; `默认存储根`, `默认资源库位置` |
| `reconnect` | `Reconnect` | `重新连接` | Re-points a registered Repository or Storage Location at the folder that now holds its identity after an external move or remount. It never moves data and is offered only while the registered original is positively unavailable; an unreadable original is not unavailable. | `Relocate`, `Move`, `Locate on disk`; `迁移`, `移动`, `定位` |
| `repository` | `Repository` | `资源库` | A concrete media storage unit under a registered Storage Location, marked by `.lumiliorepo`, with a user-visible media tree and a private `.lumilio/` workspace. | `Library`, `Libraries`; `图库`, `媒体库`, `仓库` |
| `missing` | `Missing` | `缺失` | Assets with no present entry and at least one missing entry; retained metadata returns automatically when a file returns. | `Deleted`; `已删除` |
| `trash` | `Trash` | `回收站` | Recoverable files in each Repository's `.lumilio/trash`; distinct from the OS trash. | `Recycle Bin`; `废纸篓` |
| `delete-permanently` | `Delete permanently` | `永久删除` | Explicitly confirmed unlink and purge of trashed entries. | `Delete` when the action is irreversible; `删除` for this action |
| `remove-missing-items` | `Remove missing items` | `移除缺失项` | Explicit purge of missing entries without file I/O; metadata is removed when no entry remains. | `Delete files`; `删除文件` |
| `music` | `Music` | `音乐` | The authenticated local listening domain: audio tracks, release metadata, artist credits, playlists, and transient playback state. It is a catalog projection, not a storage identity. | `Music Library` as a Repository synonym; `音乐库` as a Storage Location or Repository synonym |
| `music-browse` | `Library` | `音乐库` | The YesPlayMusic-compatible listening navigation at `music.browse.title` only; a view over local Music, never a storage identity. | `Library` anywhere describing a Repository or Storage Location |
| `music-album` | `Music Album` | `音乐专辑` | A release entity in the Music domain, separate from the existing mixed-media Albums collection. | `Album` when the UI means a mixed-media collection; `相册` for a Music release |
| `track` | `Track` | `曲目` | A playable AUDIO asset rendition with Music metadata; it is not an abstract work shared across files. | `Song` when referring to Asset identity; `歌曲` as an abstract deduplicated work |
| `artist` | `Artist` | `艺人` | An owner-scoped Music credit entity with ordered track or release relations. | `Person` / `人物` when referring to face-recognition entities |
| `playlist` | `Playlist` | `歌单` | An owner-scoped ordered list of Music entries; repeated track occurrences are independent entries. | `Album` / `专辑`; `collection` / `合集` |
| `primary-repository` | `Primary Repository` | `主资源库` | The instance's unique active primary-role Repository at `<storage.path>/primary` in the Default Storage Location. Authenticated first-run setup creates or adopts it; storage startup does not. | `Primary Library`; `主图库`, `主媒体库`, `主仓库` |
| `adopt-primary-repository` | `Adopt Primary Repository` | `接管主资源库` | The explicit setup action that registers the compatible, unregistered Repository already at `<storage.path>/primary` as the Primary Repository, keeping its identity, originals, and private state. Never implicit, never a create. | `Import`, `Attach`, `Reuse`; `导入`, `复用`, `采用` |
| `fresh-elsewhere` | `Start fresh elsewhere` | `在其他位置重新开始` | The setup alternative to adoption: the host changes the Default Storage Location (Desktop Settings → Storage, or `storage.path` in the manifest), the previous folder is left untouched, and setup creates a new Primary Repository in the new one. | `Reset`, `Reinitialize`; `重置`, `重新初始化` |
| `siglip` | `Image Semantic Analysis` | `图像语义分析` | The Lumen `siglip` capability for semantic image analysis and the features it enables. | `Semantic Search`; `语义搜索` |
| `siglip-video` | `Image Semantic Analysis (video)` | `图像语义分析（视频）` | The video-qualified presentation of `siglip`, not a fifth Lumen service; it requires the parent `siglip` capability. | A standalone Video Semantic Analysis capability; 独立的“视频语义分析”能力 |
| `face` | `Person Recognition` | `人物识别` | The Lumen `face` capability for person-related face processing. | `Face Recognition`; `人脸识别` |
| `ocr` | `OCR Text Recognition` | `OCR文字识别` | The Lumen `ocr` capability for extracting and recognizing text. | bare `OCR`; 单独的 `OCR` |
| `bioclip` | `BioCLIP Species Recognition` | `BioCLIP物种识别` | The Lumen `bioclip` capability for species classification. | bare `Species Recognition`; 单独的 `物种识别` |
| `asset` | `Asset` | `资源` | The system's noun for one managed file of any type kept in a Repository: a photograph, a video, an audio file. Every count, message, and navigation label uses it; the sidebar entry that lists them is Assets / 资源. | `item`, `photo`, `media file` as a stand-in; `资源库` (which names a Repository); `项目`, `照片`, `媒体文件` |
| `processing` | `Processing` | `处理` | The navigation label of the page that says what the Server is doing to Assets after they arrive (stages, waiting, failed) and what needs attention. It names the work, not a Repository or a Lumen capability. | `Status`, `Monitor`, `Queue`; `状态`, `监控`, `队列` |
| `favourites` | `Favourites` | `收藏` | The navigation label of the view of Assets the person has marked as liked. A favourite toggle is a verb (a heart that fills); this entry is the noun. British spelling in English. | `Favorites`, `Liked`, `Starred`; `喜欢` for Assets (Music keeps `喜欢的曲目`) |
| `insights` | `Insights` | `洞察` | The Utilities view of shooting statistics over the person's Assets (focal lengths, bodies and lenses, hours, years), drawn as rows with straight bars. | `Statistics`, `Analytics`, `Dashboard`; `统计`, `仪表盘` |
| `lumen-intelligence` | `Lumen Intelligence` | `Lumen Intelligence` | The sidebar Workbench page (`/lumen`) showing the Lumen capabilities, their coverage of the collection, and the nodes that serve them; also the heading of the Lumen switches inside Settings → AI. A view, not a setting. Named for the product (Lumen), never for one capability; the name is not translated. | `AI`, `Machine Learning`, `ML`; `Lumen 智能`, `Lumen智能`, `人工智能`, `机器学习` |
| `ai` | `AI` | `AI` | The Settings page and its navigation entry that configure both AI capabilities: Lumilio Agent (LLM provider and model) and the Lumen capability switches. The umbrella only: it never names one of the two. Its glyph is the grease pencil (`ai` icon). | `Assistant`, `ML`, `Machine Learning`; `助手`, `人工智能`, `机器学习` |
| `lumilio-agent` | `Lumilio Agent` | `Lumilio Agent` | The conversational agent: the top-bar island's prompt, the docked Agent panel, and its runs. `Agent` alone is fine where Lumilio Agent is already the subject; a prompt addresses it as `Ask Lumilio` / `向 Lumilio 提问`. The name is not translated. | `Assistant`, `AI` for the agent itself; `助手`, `智能助手`, `AI 助手` |
| `pinboard` | `Pinboard` | `图板` | The Collections page (`/collections/pinboard`) holding pinned Lumilio Agent results (frozen snapshots and live views rendered as switchable cover, stat, timeline, or mosaic cards). It works even when Lumilio Agent is disabled or not configured. | `Board`, `Dashboard`, `Widgets`; `看板`, `仪表盘`, `小组件` |

Use the exact labels when naming these entities. English plurals are `Storage
Locations` and `Repositories`; qualifiers do not create aliases—use `Default
Storage Location` and `Primary Repository`. Do not collapse a Storage Location
and a Repository into one concept.

## Technical identifier mapping

Catalog, HTTP, and Go identifiers use `StorageLocation`, `storage_location`,
or `StorageLocations`. The only retained exception is the on-disk marker
filename `.lumilioroot` (and its lock file `.lumilioroot.lock`). Do not
introduce `StorageRoot`, `RepositoryRoot`, `root_id`, or `roots` as Storage
Location identifiers.

| Product concept | Technical identifiers | Interpretation |
| --- | --- | --- |
| Storage Location | `.lumilioroot` | Portable on-disk Storage Location identity; the marker name is a format, not a user-facing label. |
| Storage Location | `storage_locations`, `repositories.storage_location_id`, `storage_location_id`, `storage_location` | Catalog row, foreign key, and JSON fields for a Storage Location. |
| Storage Location | `repo.StorageLocation`, `StorageLocation*`, `StorageLocationID`, `ErrStorageLocation*` | SQLC and Go symbols for Storage Location state, identity, lifecycle, and errors. |
| Storage Location | `/api/v1/storage/view`, `StorageViewResponseDTO`, `storage_locations` | Admin HTTP read model for Storage Location registration. |
| Storage Location | `/api/v1/storage/locations/{id}/detach-impact`, `/api/v1/storage/locations/{id}/detach` | Location registration lifecycle commands (already namespaced under `/storage/`). |
| Storage Location | `useStorageView`, `storageViewQueryKey`, `useStorageLocations` | Frontend adapters over `/api/v1/storage/view`. |
| Repository (selectors) | `/api/v1/storage/targets`, `StorageTargetDTO`, `StorageTargetsResponseDTO` | Non-admin browse/upload selector contract (replaces `IndexingRepositoryOptionDTO` and `GET /assets/indexing/repositories`). |
| Primary Repository (setup) | `POST /api/v1/setup/primary-repository` | Authenticated initial Primary Repository creation outside completed-setup gates. |
| Default Storage Location | `storage.path`, `storage_locations.kind = 'default'`, `GetDefaultStorageLocation` | The single non-removable Default Storage Location. |
| Repository | `.lumiliorepo`, `repositories`, `repo_id`, `repository_id`, `Repository*` | Repository identity, catalog rows, and domain symbols. |
| Primary Repository | `repositories.role = 'primary'`, `<storage.path>/primary` | The unique Primary Repository role and fixed directory. |

Do not add cosmetic aliases such as a second Go type for `repo.StorageLocation`.
When extending an existing technical contract, follow Storage Location
identifiers rather than creating parallel spellings. Comments, API
descriptions, logs intended for operators, and UI text name the mapped product
concept. ROE content Locations (`asset_locations.location_id`) and geo
`/locations/*` routes are a different Location concept and stay unchanged.
The git project tree may still be called a repository root.

The Chinese exception `打开项目仓库` refers to the source-code repository and
is not a Repository synonym.

## Procedure

Run from `web/` (or use the stated root Task target):

1. Consult the registry. When adding or changing a product term, update its row
   first; do not establish a one-off label or definition in another file.
2. Write code: `t("dotted.key", "English default")`. The inline default records
   source intent, provides the runtime fallback, and tells the extractor the key
   exists. When the string names a registered product term, copy the English
   label from the table into the default; do not paraphrase it.
   The key must be a literal at the `t()` call: the extractor deletes keys it
   only sees as data (`t(table[state].key)`). Map an enum to copy with
   `Record<State, (t: TFunction) => string>` whose entries call `t` directly,
   as in `repositories/flows/storage-panel/storageStateCopy.ts`.
3. Extract with `task web:i18n:extract` from the root, or
   `vp exec i18next-cli extract` from `web/`. The extractor creates and removes
   keys, but preserves values for existing keys; it does not synchronize a
   changed inline default into the existing English translation.
4. Update the English value for each changed existing key, then fill or update
   the corresponding Chinese value. Modify values only for keys present after
   extraction. Use the table's labels for registered terms; never manually add,
   move, rename, or delete keys.
5. When a terminology row or forbidden synonym changes, update
   `web/src/lib/i18n/productTerminology.test.ts` and
   `server/tools/terminology` in the same change wherever deterministic
   enforcement is possible. Keep exceptions narrow and technical.
6. Verify `vp exec i18next-cli status` from `web/` reports 100% zh coverage.
   Run `task web:test` for Web strings and `task terminology:check` whenever
   terminology or its cross-surface gate changes.

`task web:test` includes `web/src/lib/i18n/productTerminology.test.ts`.
`task terminology:check` scans human-facing Web/Desktop text, docs, READMEs,
API operation docs, and generated API docs for retired product terms, and checks
that every closed code set the API contract exposes (storage risks, action
codes, blockers, candidate classes, recovery classes) has literal en/zh copy
in its Web and Desktop presenters.

E2E and integration specs must not embed UI copy; they resolve names through
the `en` bundle
([lumilio-e2e-spec](../lumilio-e2e-spec/SKILL.md),
[lumilio-integration-spec](../lumilio-integration-spec/SKILL.md)).

## Report

Report the translation keys and terminology rows added or changed, the gates
updated, and the final `status` coverage figure.
