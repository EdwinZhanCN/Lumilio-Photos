# Lumilio

Lumilio owns Lumilio Agent, the authenticated agent experience: the top-bar island,
the docked agent panel, streamed agent blocks, contextual asset
handoff, mentions, slash modes, and Pinboard (`/collections/pinboard`). Media,
collections, people, and settings remain in their own features and contribute
only explicit context or public data. Every other feature works without the
agent; nothing outside this one is gated on it.

## State

[useLumilioChatStore](./state/chatStore.ts) owns thread/run identity, streamed blocks,
generation and error state, confirmation interrupts, token usage, and
send/retry/resume/stop/new-conversation commands. A turn that fails before
any output can be retried with the same in-memory request scope.
[saveAgentSession](./state/chatSessionPersistence.ts) keeps the settled transcript, thread identity, and
any pending confirmation identity in per-tab `sessionStorage`, bounded by
the server's two-hour conversation memory. A reload restores the thread,
marks unfinished tools cancelled, keeps an undecided confirmation
actionable, and reconciles a submitted confirmation through the scoped
effect-status endpoint instead of replaying the mutation.
[useContextStore](../../lib/agent/index.ts) is the lower shared context bus for current
selections and viewer context. [useDockStore](../../lib/agent/index.ts) owns whether the panel
is open; [usePanelStore](./state/panelStore.ts) owns the rest of its presentation: whether it
is maximised, and its docked width, the one client preference, kept in
`localStorage` and clamped to 320 to 640 px. [useIslandStore](./state/islandStore.ts)
remembers whether the island is a search field or the agent's prompt,
so the narrow top bar can fold it away and bring it back as it was.

Pins, ref hydration, widget data, mention sources, and capabilities remain
TanStack Query server state. Closing the panel does not cancel a run.
[resetLumilioSession](./state/resetSession.ts) is the user-session boundary: it starts a
best-effort server cancellation, closes transport, and clears chat,
persisted transcript, context state, and the island's mode.

## Flows

```mermaid
flowchart TD
    SHELL["app shell"] --> PANEL["AgentPanel"]
    SHELL --> ISLAND["LumilioIsland"]
    VIEWER["asset viewer"] -->|"agent button"| PANEL
    ISLAND -->|"search"| ROUTES["Assets or Music search"]
    ISLAND -->|"prompt"| STORE
    ISLAND -->|"open in panel"| PANEL
    ISLAND -->|"pin result"| PINBOARD["/collections/pinboard"]
    PANEL -->|"panel closed: nothing mounted"| NONE["no queries"]
    PANEL --> VIEW["AgentPanelView"]
    VIEW --> INPUT["composer"]
    INPUT --> STORE["useLumilioChatStore"]
    STORE --> SSE["agent stream"]
    SSE --> WIDGET["inline result"]
    WIDGET -->|"pin"| PINBOARD
```

[AgentPanel](./flows/chat/ChatDock.tsx) (also exported as [ChatDock](./flows/chat/ChatDock.tsx)) is a right-edge
drawer portaled to `document.body`: open, resized, or maximised, it overlays
the viewport on `z-agent` without changing the main view's width; below
1024 px it is a full-screen dialog. Over the asset viewer it overlays the
right side. Closed it renders nothing, and its renderer [AgentPanelView](./flows/chat/AgentPanelView.tsx),
with its queries and the markdown chunk, loads only once it has been opened. When the agent
is disabled or not configured the panel says so in one sentence with a link
to Settings. The top bar has no panel toggle: the panel opens from the
island's trace and from the asset viewer.

[Pinboard](./routes/Pinboard.tsx) (`/collections/pinboard`) is a standalone Collections Table
page rendered by [PinsView](./flows/pins/PinsView.tsx). It stays readable even while Lumilio
Agent is disabled or not configured, and `/lumilio` redirects to it.
Asset-owned contributors publish selected or viewed media through
[useBrowseSelectionContext](../assets/flows/browse/useBrowseSelectionContext.ts) and [useViewerContextContributor](../assets/flows/viewer/useViewerContextContributor.ts);
the composer shows each contribution as a chip the person can drop for one
send.

[LumilioIsland](./flows/island/LumilioIsland.tsx) is the top bar's one field. The shell keeps
searching (where a query goes); the island's toggle turns the field into
a prompt on the same conversation as the panel, so a run started in either
can be followed, stopped, approved, or continued in the other.
[islandTrace](./model/trace.ts) maps the last agent turn onto the island's steps
and [panelStep](./model/trace.ts) maps a tool call onto the panel's; both draw through
the `@lumilio/ui` agent surfaces (island, composer, steps, approval card),
which hold no copy: [LumilioAgentStrings](./modules/agentStrings.tsx) fills it from i18n.
[IslandResultBody](./flows/island/IslandResultBody.tsx) renders a compact four-tile preview for result
steps inside the island with direct pinning to Pinboard and a one-click jump
into `/assets?pin=...`. The panel composer combines text, typed mentions
from [useMentionCandidates](./modules/mentions/useMentionCandidates.ts), slash modes, send, and Stop; the mention
queries run only while the island is a prompt or the panel is open. A
confirmation block pauses a consequential action until a durable effect
receipt arrives, in the panel or the island alike. Inline results in the
panel render through [InlineWidgetCard](./modules/widgets/chrome/InlineWidgetCard.tsx); pinning copies the server
snapshot, and [PinsView](./flows/pins/PinsView.tsx) lists the pins as [PinCard](./modules/widgets/chrome/PinCard.tsx)s rendered
through the widget registry.

## Data

[streamAgent](./api/agentStream.ts) opens authenticated SSE for chat/resume.
`session_info` binds a run, text becomes [TextBlock](./model/chatTypes.ts), tool/widget side
channels become [ToolBlock](./model/chatTypes.ts)/[WidgetBlock](./model/chatTypes.ts), and interrupts become
[ConfirmBlock](./model/chatTypes.ts). Stream failures carry a generated Problem Reference;
[AgentPanelView](./flows/chat/AgentPanelView.tsx) localizes that reference from current i18n state
instead of storing display copy. [cancelAgentRun](./api/agentStream.ts) targets the exact
thread/run; [cancelActiveBlocks](./state/blocks.ts) preserves partial text while marking
unfinished blocks stopped.

[createMentionSources](./modules/mentions/mentionSources.ts) builds typed person, album, pin, camera, and
lens constraints. Ref events carry handles rather than full media payloads;
[useWidgetData](./modules/widgets/useWidgetData.ts) hydrates ref or pin metadata and widget assets remain
separate queries. The root `index.ts` exports only the panel surfaces, the
island, and session reset; stream, widget, and store internals are private.
