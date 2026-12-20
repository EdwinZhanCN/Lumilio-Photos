# Release notes

One file per published tag, written for users (grouped New / Fixed / Known
issues / Upgrading, the product terms of [AGENTS.md](../../AGENTS.md#rules),
no internal names):

- `<tag>.md` — English
- `<tag>.zh-cn.md` — Simplified Chinese

The release workflow (`.github/workflows/release.yml`, "Write release
introduction") appends both files, when they exist for the pushed tag, to the
GitHub Release body after the generated introduction. The documentation site
renders the same files at `user-manual/introduction/release-notes` (en) and
`zh-cn/user-manual/reference/release-notes` (zh-cn) through VitePress
includes, so the notes are written once. Links inside the notes are absolute
`https://docs.lumilio.org/...` URLs because the files render both on GitHub
and on the site.

Until a tag is cut, its notes collect in `unreleased.md` and
`unreleased.zh-cn.md`: a PR that changes user-visible behaviour adds or edits
the matching line there, in both languages. Cutting the tag renames the two
files to `<tag>.md` and `<tag>.zh-cn.md` (with the tag in the heading) in the
release PR, and the next change starts a fresh pair.
