# Lumilio

Lumilio owns the authenticated assistant experience: the top-bar island,
the docked assistant panel, streamed assistant blocks, contextual asset
handoff, mentions, slash modes, and pinned results. Media, collections, people, and settings remain
in their own features and contribute only explicit context or public data.
Every other feature works without the assistant; nothing outside this one
is gated on it.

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
[useContextStore](../../lib/assistant/index.ts) is the lower shared context bus for current
selections and viewer context. [useDockStore](../../lib/assistant/index.ts) owns whether the panel
is open, so the top-bar toggle and its shortcut stay in the shell;
[usePanelStore](./state/panelStore.ts) owns the rest of its presentation: the active tab,
whether it is maximised, and its docked width, the one client preference,
kept in `localStorage` and clamped to 320 to 640 px. [useIslandStore](./state/islandStore.ts)
remembers whether the island is a search field or the assistant's prompt,
so the narrow top bar can fold it away and bring it back as it was.

Pins, ref hydration, widget data, mention sources, and capabilities remain
TanStack Query server state. Closing the panel does not cancel a run.
[resetLumilioSession](./state/resetSession.ts) is the user-session boundary: it starts a
best-effort server cancellation, closes transport, and clears chat,
persisted transcript, context state, and the island's mode.

## Flows

```mermaid
flowchart TD
    SHELL["app shell"] --> PANEL["AssistantPanel"]
    SHELL --> ISLAND["AssistantIsland"]
    VIEWER["asset viewer"] -->|"assistant button"| PANEL
    ISLAND -->|"search"| ROUTES["Assets or Music search"]
    ISLAND -->|"prompt"| STORE
    ISLAND -->|"open in panel"| PANEL
    ROUTE["/lumilio"] -->|"open on Pins, maximised"| PANEL
    PANEL -->|"panel closed: nothing mounted"| NONE["no queries"]
    PANEL --> VIEW["AssistantPanelView"]
    VIEW --> CHAT["Chat tab"]
    VIEW --> PINS["Pins tab"]
    VIEW --> INPUT["composer"]
    INPUT --> STORE["useLumilioChatStore"]
    STORE --> SSE["agent stream"]
    SSE --> WIDGET["inline result"]
    WIDGET --> PIN["pin"]
    PIN --> PINS
```

[AssistantPanel](./flows/chat/ChatDock.tsx) (also exported as [ChatDock](./flows/chat/ChatDock.tsx)) is a flex sibling
of the page content: open, it pushes the page; maximised, it fills the
content area; below 1024 px it is a full-screen layer. It sits on `z-agent`,
so above the asset viewer it overlays the right side. Closed it renders
nothing, and its renderer [AssistantPanelView](./flows/chat/AssistantPanelView.tsx), with its queries and
the markdown chunk, loads only once it has been opened. When the assistant
is disabled or not configured the panel says so in one sentence with a link
to Settings. The top bar has no panel toggle: the panel opens from the
island's trace, from the asset viewer, and at `/lumilio`.
`/lumilio` has no page: [LumilioChat](./routes/LumilioChat.tsx) opens the panel maximised on
the Pins tab and sends the person home. Asset-owned contributors publish
selected or viewed media through [useBrowseSelectionContext](../assets/flows/browse/useBrowseSelectionContext.ts) and
[useViewerContextContributor](../assets/flows/viewer/useViewerContextContributor.ts); the composer shows each contribution
as a chip the person can drop for one send.

[AssistantIsland](./flows/island/AssistantIsland.tsx) is the top bar's one field. The shell keeps
searching (where a query goes); the island's toggle turns the field into
a prompt on the same conversation as the panel, so a run started in either
can be followed, stopped, approved, or continued in the other.
[islandTrace](./model/trace.ts) maps the last assistant turn onto the island's steps
and [panelStep](./model/trace.ts) maps a tool call onto the panel's; both draw through
the `@lumilio/ui` agent surfaces (island, composer, steps, approval card),
which hold no copy: [LumilioAgentStrings](./modules/agentStrings.tsx) fills it from i18n. The
panel composer combines text, typed mentions from
[useMentionCandidates](./modules/mentions/useMentionCandidates.ts), slash modes, send, and Stop; the mention
queries run only while the island is a prompt or the panel is open. A
confirmation block pauses a consequential action until a durable effect
receipt arrives, in the panel or the island alike. Inline
results render through [InlineWidgetCard](./modules/widgets/chrome/InlineWidgetCard.tsx); pinning copies the server
snapshot, and [PinsView](./flows/pins/PinsView.tsx) lists the pins as [PinCard](./modules/widgets/chrome/PinCard.tsx)s rendered
through the widget registry.

## Data

[streamAgent](./api/agentStream.ts) opens authenticated SSE for chat/resume.
`session_info` binds a run, text becomes [TextBlock](./model/chatTypes.ts), tool/widget side
channels become [ToolBlock](./model/chatTypes.ts)/[WidgetBlock](./model/chatTypes.ts), and interrupts become
[ConfirmBlock](./model/chatTypes.ts). Stream failures carry a generated Problem Reference;
[AssistantPanelView](./flows/chat/AssistantPanelView.tsx) localizes that reference from current i18n state
instead of storing display copy. [cancelAgentRun](./api/agentStream.ts) targets the exact
thread/run; [cancelActiveBlocks](./state/blocks.ts) preserves partial text while marking
unfinished blocks stopped.

[createMentionSources](./modules/mentions/mentionSources.ts) builds typed person, album, pin, camera, and
lens constraints. Ref events carry handles rather than full media payloads;
[useWidgetData](./modules/widgets/useWidgetData.ts) hydrates ref or pin metadata and widget assets remain
separate queries. The root `index.ts` exports only the panel surfaces, the
island, and session reset; stream, widget, and store internals are private.
