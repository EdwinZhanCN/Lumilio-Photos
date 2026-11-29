# Repository Layout

Every Repository is an ordinary folder. Your originals stay where you put them; Lumilio keeps its own data in one hidden folder, `.lumilio/`, sorted by what the data is and how it may be treated.

```text
<Repository>/
├── .lumiliorepo          identity and settings of the Repository
├── .lumiliorepo.lock     held while a Server uses the Repository
├── inbox/                where uploads and cloud imports land
├── <your folders>/       your originals
└── .lumilio/
    ├── user/             what people authored: Studio edits, asset sidecars
    ├── trash/            deleted originals, kept until the Trash expires them
    ├── cache/            thumbnails, web versions, waveforms, face crops
    ├── work/             uploads and writes in progress
    ├── quarantine/       bytes kept for your decision
    └── logs/             this Repository's operation and error logs
```

Lumilio may also create short-lived files named `.lumilio-tmp-…` next to `.lumiliorepo`; they disappear on their own and are never media.

## What each folder holds

| Folder | Holds | Safe to delete? | Back up? |
| --- | --- | --- | --- |
| `user/` | Studio edits and asset sidecars. People made them; nothing can rebuild them. | No | Yes |
| `trash/` | Originals you deleted, until the Trash's retention period expires them. | Only through the Trash | Yes |
| `cache/` | Thumbnails, web-playable versions, waveforms, and face crops. Lumilio rebuilds anything missing. | Yes, the whole folder, while the Server is stopped | No (it carries a `CACHEDIR.TAG`) |
| `work/` | Uploads and writes in progress. | No | No |
| `quarantine/` | Failed uploads and anything a start or a reopened Repository could not place. | Only from the Recovery inventory | Yes |
| `logs/` | Operation and error logs, rotated by size. | Yes | Optional |

Anything else under `.lumilio/`, such as folders an older or newer build wrote, is kept unchanged and shown as unknown. Lumilio never deletes it.

## Asset sidecars

Each file that has a rating, a like, or tags you added gets a small JSON file at `.lumilio/user/assets/<its path>.json`, for example `.lumilio/user/assets/trips/beach.jpg.json` for `trips/beach.jpg`. Lumilio writes it shortly after you change those facts, bound to the exact bytes of the file, and keeps it with the file: moving or renaming the file inside the Repository moves the sidecar, a file in the Trash keeps it until the Trash is emptied, and a file that goes missing keeps it in case it comes back. Deleting a file permanently, or removing it as a missing item, removes its sidecar. Tags that Lumen suggested are not part of it.

Because the sidecars live in the Repository, the ratings, likes and tags come back whenever a catalog meets the folder again: after the catalog is lost, when you open the Repository in another installation, when setup adopts a Primary Repository, and when you add a copy as a separate Repository. A sidecar only applies to the file whose bytes it was written for. Albums, People, Events and share links are not in the folder; keep a database backup for those.

A file keeps its ratings, likes and tags only in the catalog when its sidecar cannot be written: when one name in the sidecar path would be longer than 255 bytes, or when something else already occupies the sidecar path. Lumilio never removes what is in the way.

## What Lumilio does on its own

- **At every start**, Lumilio recreates any missing folder above. Anything an interrupted run left in `work/` moves into `quarantine/recovery/`, listed as an unfinished upload or, for a sidecar or edit that was being saved, an interrupted write. The exceptions are an upload that is still waiting to be imported and an upload your browser can resume. Nothing is deleted. The moved files appear in the Repository's **Recovery inventory** on the Storage page, where you can export or delete each one.
- **While running**, an upload that nothing will finish is removed once it has been idle for an hour. An upload that cannot be assembled moves to `quarantine/uploads/` instead.
- **The cache** is cleaned of files no Asset refers to any more.
- **Logs** rotate at 50 MB and keep five compressed generations for up to 14 days.

## Backups

Back up the whole Repository folder, or exclude `.lumilio/cache/` and `.lumilio/work/` to save space. Backup tools that honor `CACHEDIR.TAG` skip `cache/` automatically. Never restore only part of `.lumilio/` over a running Server.

Do not move files into `.lumilio/` or edit them by hand; see [Storage Locations and Repositories](./repositories).
