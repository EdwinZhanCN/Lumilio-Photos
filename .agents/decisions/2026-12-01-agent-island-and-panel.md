# Decision: The top-bar field is the Search / Agent Island, and the panel is built from the same parts

Status: implemented 2026-12-01. It amends the Top bar line of
[DESIGN.md](../../docs/DESIGN.md) section 5 and adds the island to the
moments of section 3.

## Problem

The island was designed in the DEV gallery (`/__ui`) as a two-form surface
(a 36 px pill that springs open to 256 px) with its own motion kit, but it
was a specimen: sample data, English copy, no store. The assistant panel
beside it was the previous generation: a plain textarea composer with a
two-level mention menu, tool calls as text lines, and a static confirmation
box. The two would have drawn the same run in two unrelated languages.

## Decision

- **The motion kit is a primitive.** `ui/spring` (live springs that turn
  around mid-flight, baked springs for one-shot WAAPI poses, `Swap`,
  presence for keyed lists, `GlideHighlight`, `Appear`) is exported from
  `@lumilio/ui`. Everything honours reduced motion as an opacity change.
- **The agent surfaces are primitives with no copy.** `ui/agent` holds the
  island, the panel composer (`AgentComposer`), the steps thread
  (`AgentSteps`), the approval card (`ApprovalCard`), and their shared parts:
  one picker, one set of folding chips, one rim light (`RimLight`: a comet
  while a run works, an amber breath while an approval waits). All copy comes
  from `AgentStringsProvider`; the assistant feature fills it from i18n
  (`LumilioAgentStrings`). The gallery shows both surfaces with simulated
  runs.
- **One conversation, two windows.** `AssistantIsland` (features/lumilio)
  drives the island from `useLumilioChatStore`, the same store as the panel.
  A turn sent from either is followed, stopped, approved, or continued in the
  other; the island offers "Open in the assistant panel" from its trace,
  because widgets and pins render only in the panel. The island's
  search/prompt mode lives in `useIslandStore` (not persisted, reset with the
  session) so the narrow top bar can fold it away and bring it back.
- **The shell keeps searching.** `app/shell/TopSearch` owns where a query
  goes (Assets or Music) and `Ctrl/Cmd+K`; it renders the island and hands
  it the search value. Without a ready assistant the island is only a search
  field (no toggle), so the base workflow never depends on the assistant.
- **Mentions are one flat, typed list.** The two-level `@` menu (type, then
  entity) became one list with the type as a caption, filtered as the person
  types, in both surfaces (`useMentionCandidates`). Its queries run only
  while the island is a prompt or the panel is open, so the always-mounted
  island costs nothing in search mode.
- **Steps, not log lines.** Consecutive tool calls in the panel are one
  thread of steps; a run of three or more settled steps folds into one line.
  `islandTrace` and `panelStep` (pure, unit-tested) map store blocks onto
  the two surfaces; an approval's trace id is its interrupt id, so a decision
  in the island routes straight to `confirmInterrupt`.

## Consequences

- `MentionInput`, `ContextChips`, `ScopeChip`, and `ToolCallBlock` are gone;
  their behaviour lives in the primitives above.
- The E2E contract is unchanged: one `textarea` (the panel composer), the
  `Send` and `Confirm` names, the confirmation title text, and the top bar's
  `searchbox` named "Search assets". The island's prompt is an `input`
  (`combobox`), so it never collides with the panel's textarea.
- The island loops (the rim comet, the approval breath) only while the
  assistant works or waits; that is the same allowance DESIGN gives the
  assistant glyph.
- 2026-12-02 (owner): the top bar's assistant panel toggle and its
  `Ctrl/Cmd+J` shortcut are removed; the island is the top bar's only way to
  the assistant. The panel opens from the island's trace ("Open in the
  assistant panel"), from the asset viewer's assistant button, and at
  `/lumilio`.
- 2026-12-02 (owner): the assistant glyph is a grease pencil (china marker)
  with the stroke it has just drawn: the light table's tool for circling a
  pick. It replaces the split pyramid, which read as nothing at 16 px. A full
  ring around a diagonal pencil was rejected because at 16 px it is the
  magnifying glass of Search, which the island's toggle sits next to.
