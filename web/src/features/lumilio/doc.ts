/**
 * # Lumilio
 *
 * Lumilio owns Lumilio Agent, the authenticated agent experience: the top-bar island,
 * the docked agent panel, streamed agent blocks, contextual asset
 * handoff, mentions, slash modes, and Pinboard (`/collections/pinboard`). Media,
 * collections, people, and settings remain in their own features and contribute
 * only explicit context or public data. Every other feature works without the
 * agent; nothing outside this one is gated on it.
 *
 * ## State
 *
 * {@link useLumilioChatStore} owns thread/run identity, streamed blocks,
 * generation and error state, confirmation interrupts, token usage, and
 * send/retry/resume/stop/new-conversation commands. A turn that fails before
 * any output can be retried with the same in-memory request scope.
 * {@link saveAgentSession} keeps the settled transcript, thread identity, and
 * any pending confirmation identity in per-tab `sessionStorage`, bounded by
 * the server's two-hour conversation memory. A reload restores the thread,
 * marks unfinished tools cancelled, keeps an undecided confirmation
 * actionable, and reconciles a submitted confirmation through the scoped
 * effect-status endpoint instead of replaying the mutation.
 * {@link useContextStore} is the lower shared context bus for current
 * selections and viewer context. {@link useDockStore} owns whether the panel
 * is open; {@link usePanelStore} owns the rest of its presentation: whether it
 * is maximised, and its docked width, the one client preference, kept in
 * `localStorage` and clamped to 320 to 640 px. {@link useIslandStore}
 * remembers whether the island is a search field or the agent's prompt,
 * so the narrow top bar can fold it away and bring it back as it was.
 *
 * Pins, ref hydration, widget data, mention sources, and capabilities remain
 * TanStack Query server state. Closing the panel does not cancel a run.
 * {@link resetLumilioSession} is the user-session boundary: it starts a
 * best-effort server cancellation, closes transport, and clears chat,
 * persisted transcript, context state, and the island's mode.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart TD
 *     SHELL["app shell"] --> PANEL["AgentPanel"]
 *     SHELL --> ISLAND["LumilioIsland"]
 *     VIEWER["asset viewer"] -->|"agent button"| PANEL
 *     ISLAND -->|"search"| ROUTES["Assets or Music search"]
 *     ISLAND -->|"prompt"| STORE
 *     ISLAND -->|"open in panel"| PANEL
 *     ISLAND -->|"pin result"| PINBOARD["/collections/pinboard"]
 *     PANEL -->|"panel closed: nothing mounted"| NONE["no queries"]
 *     PANEL --> VIEW["AgentPanelView"]
 *     VIEW --> INPUT["composer"]
 *     INPUT --> STORE["useLumilioChatStore"]
 *     STORE --> SSE["agent stream"]
 *     SSE --> WIDGET["inline result"]
 *     WIDGET -->|"pin"| PINBOARD
 * ```
 *
 * {@link AgentPanel} (also exported as {@link ChatDock}) is a right-edge
 * drawer portaled to `document.body`: open, resized, or maximised, it overlays
 * the viewport on `z-agent` without changing the main view's width; below
 * 1024 px it is a full-screen dialog. Over the asset viewer it overlays the
 * right side. Closed it renders nothing, and its renderer {@link AgentPanelView},
 * with its queries and the markdown chunk, loads only once it has been opened. When the agent
 * is disabled or not configured the panel says so in one sentence with a link
 * to Settings. The top bar has no panel toggle: the panel opens from the
 * island's trace and from the asset viewer.
 *
 * {@link Pinboard} (`/collections/pinboard`) is a standalone Collections Table
 * page rendered by {@link PinsView}. It stays readable even while Lumilio
 * Agent is disabled or not configured, and `/lumilio` redirects to it.
 * Asset-owned contributors publish selected or viewed media through
 * {@link useBrowseSelectionContext} and {@link useViewerContextContributor};
 * the composer shows each contribution as a chip the person can drop for one
 * send.
 *
 * {@link LumilioIsland} is the top bar's one field. The shell keeps
 * searching (where a query goes); the island's toggle turns the field into
 * a prompt on the same conversation as the panel, so a run started in either
 * can be followed, stopped, approved, or continued in the other.
 * {@link islandTrace} maps the last agent turn onto the island's steps
 * and {@link panelStep} maps a tool call onto the panel's; both draw through
 * the `@lumilio/ui` agent surfaces (island, composer, steps, approval card),
 * which hold no copy: {@link LumilioAgentStrings} fills it from i18n.
 * {@link IslandResultBody} renders a compact four-tile preview for result
 * steps inside the island with direct pinning to Pinboard and a one-click jump
 * into `/assets?pin=...`. The panel composer combines text, typed mentions
 * from {@link useMentionCandidates}, slash modes, send, and Stop; the mention
 * queries run only while the island is a prompt or the panel is open. A
 * confirmation block pauses a consequential action until a durable effect
 * receipt arrives, in the panel or the island alike. Inline results in the
 * panel render through {@link InlineWidgetCard}; pinning copies the server
 * snapshot, and {@link PinsView} lists the pins as {@link PinCard}s rendered
 * through the widget registry.
 *
 * ## Data
 *
 * {@link streamAgent} opens authenticated SSE for chat/resume.
 * `session_info` binds a run, text becomes {@link TextBlock}, tool/widget side
 * channels become {@link ToolBlock}/{@link WidgetBlock}, and interrupts become
 * {@link ConfirmBlock}. Stream failures carry a generated Problem Reference;
 * {@link AgentPanelView} localizes that reference from current i18n state
 * instead of storing display copy. {@link cancelAgentRun} targets the exact
 * thread/run; {@link cancelActiveBlocks} preserves partial text while marking
 * unfinished blocks stopped.
 *
 * {@link createMentionSources} builds typed person, album, pin, camera, and
 * lens constraints. Ref events carry handles rather than full media payloads;
 * {@link useWidgetData} hydrates ref or pin metadata and widget assets remain
 * separate queries. The root `index.ts` exports only the panel surfaces, the
 * island, and session reset; stream, widget, and store internals are private.
 *
 * @module
 */
import type { cancelAgentRun, streamAgent } from "./api/agentStream.ts";
import type { AgentPanelView } from "./flows/chat/AgentPanelView.tsx";
import type { AgentPanel, ChatDock } from "./flows/chat/ChatDock.tsx";
import type { IslandResultBody } from "./flows/island/IslandResultBody.tsx";
import type { LumilioIsland } from "./flows/island/LumilioIsland.tsx";
import type { PinsView } from "./flows/pins/PinsView.tsx";
import type { ConfirmBlock, TextBlock, ToolBlock, WidgetBlock } from "./model/chatTypes.ts";
import type { islandTrace, panelStep } from "./model/trace.ts";
import type { LumilioAgentStrings } from "./modules/agentStrings.tsx";
import type { createMentionSources } from "./modules/mentions/mentionSources.ts";
import type { useMentionCandidates } from "./modules/mentions/useMentionCandidates.ts";
import type { InlineWidgetCard } from "./modules/widgets/chrome/InlineWidgetCard.tsx";
import type { PinCard } from "./modules/widgets/chrome/PinCard.tsx";
import type { useWidgetData } from "./modules/widgets/useWidgetData.ts";
import type Pinboard from "./routes/Pinboard.tsx";
import type { cancelActiveBlocks } from "./state/blocks.ts";
import type { useLumilioChatStore } from "./state/chatStore.ts";
import type { useIslandStore } from "./state/islandStore.ts";
import type { usePanelStore } from "./state/panelStore.ts";
import type { resetLumilioSession } from "./state/resetSession.ts";
import type { saveAgentSession } from "./state/chatSessionPersistence.ts";
import type { useBrowseSelectionContext } from "../assets/flows/browse/useBrowseSelectionContext.ts";
import type { useViewerContextContributor } from "../assets/flows/viewer/useViewerContextContributor.ts";
import type { useContextStore, useDockStore } from "../../lib/agent/index.ts";
