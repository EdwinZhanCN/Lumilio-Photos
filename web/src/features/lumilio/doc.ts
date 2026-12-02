/**
 * # Lumilio
 *
 * Lumilio owns the authenticated assistant experience: the top-bar island,
 * the docked assistant panel, streamed assistant blocks, contextual asset
 * handoff, mentions, slash modes, and pinned results. Media, collections, people, and settings remain
 * in their own features and contribute only explicit context or public data.
 * Every other feature works without the assistant; nothing outside this one
 * is gated on it.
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
 * is open, so the top-bar toggle and its shortcut stay in the shell;
 * {@link usePanelStore} owns the rest of its presentation: the active tab,
 * whether it is maximised, and its docked width, the one client preference,
 * kept in `localStorage` and clamped to 320 to 640 px. {@link useIslandStore}
 * remembers whether the island is a search field or the assistant's prompt,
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
 *     SHELL["app shell"] --> PANEL["AssistantPanel"]
 *     SHELL --> ISLAND["AssistantIsland"]
 *     VIEWER["asset viewer"] -->|"assistant button"| PANEL
 *     ISLAND -->|"search"| ROUTES["Assets or Music search"]
 *     ISLAND -->|"prompt"| STORE
 *     ISLAND -->|"open in panel"| PANEL
 *     ROUTE["/lumilio"] -->|"open on Pins, maximised"| PANEL
 *     PANEL -->|"panel closed: nothing mounted"| NONE["no queries"]
 *     PANEL --> VIEW["AssistantPanelView"]
 *     VIEW --> CHAT["Chat tab"]
 *     VIEW --> PINS["Pins tab"]
 *     VIEW --> INPUT["composer"]
 *     INPUT --> STORE["useLumilioChatStore"]
 *     STORE --> SSE["agent stream"]
 *     SSE --> WIDGET["inline result"]
 *     WIDGET --> PIN["pin"]
 *     PIN --> PINS
 * ```
 *
 * {@link AssistantPanel} (also exported as {@link ChatDock}) is a flex sibling
 * of the page content: open, it pushes the page; maximised, it fills the
 * content area; below 1024 px it is a full-screen layer. It sits on `z-agent`,
 * so above the asset viewer it overlays the right side. Closed it renders
 * nothing, and its renderer {@link AssistantPanelView}, with its queries and
 * the markdown chunk, loads only once it has been opened. When the assistant
 * is disabled or not configured the panel says so in one sentence with a link
 * to Settings. The top bar has no panel toggle: the panel opens from the
 * island's trace, from the asset viewer, and at `/lumilio`.
 * `/lumilio` has no page: {@link LumilioChat} opens the panel maximised on
 * the Pins tab and sends the person home. Asset-owned contributors publish
 * selected or viewed media through {@link useBrowseSelectionContext} and
 * {@link useViewerContextContributor}; the composer shows each contribution
 * as a chip the person can drop for one send.
 *
 * {@link AssistantIsland} is the top bar's one field. The shell keeps
 * searching (where a query goes); the island's toggle turns the field into
 * a prompt on the same conversation as the panel, so a run started in either
 * can be followed, stopped, approved, or continued in the other.
 * {@link islandTrace} maps the last assistant turn onto the island's steps
 * and {@link panelStep} maps a tool call onto the panel's; both draw through
 * the `@lumilio/ui` agent surfaces (island, composer, steps, approval card),
 * which hold no copy: {@link LumilioAgentStrings} fills it from i18n. The
 * panel composer combines text, typed mentions from
 * {@link useMentionCandidates}, slash modes, send, and Stop; the mention
 * queries run only while the island is a prompt or the panel is open. A
 * confirmation block pauses a consequential action until a durable effect
 * receipt arrives, in the panel or the island alike. Inline
 * results render through {@link InlineWidgetCard}; pinning copies the server
 * snapshot, and {@link PinsView} lists the pins as {@link PinCard}s rendered
 * through the widget registry.
 *
 * ## Data
 *
 * {@link streamAgent} opens authenticated SSE for chat/resume.
 * `session_info` binds a run, text becomes {@link TextBlock}, tool/widget side
 * channels become {@link ToolBlock}/{@link WidgetBlock}, and interrupts become
 * {@link ConfirmBlock}. Stream failures carry a generated Problem Reference;
 * {@link AssistantPanelView} localizes that reference from current i18n state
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
import type { AssistantPanelView } from "./flows/chat/AssistantPanelView.tsx";
import type { AssistantPanel, ChatDock } from "./flows/chat/ChatDock.tsx";
import type { AssistantIsland } from "./flows/island/AssistantIsland.tsx";
import type { PinsView } from "./flows/pins/PinsView.tsx";
import type { ConfirmBlock, TextBlock, ToolBlock, WidgetBlock } from "./model/chatTypes.ts";
import type { islandTrace, panelStep } from "./model/trace.ts";
import type { LumilioAgentStrings } from "./modules/agentStrings.tsx";
import type { createMentionSources } from "./modules/mentions/mentionSources.ts";
import type { useMentionCandidates } from "./modules/mentions/useMentionCandidates.ts";
import type { InlineWidgetCard } from "./modules/widgets/chrome/InlineWidgetCard.tsx";
import type { PinCard } from "./modules/widgets/chrome/PinCard.tsx";
import type { useWidgetData } from "./modules/widgets/useWidgetData.ts";
import type LumilioChat from "./routes/LumilioChat.tsx";
import type { cancelActiveBlocks } from "./state/blocks.ts";
import type { useLumilioChatStore } from "./state/chatStore.ts";
import type { useIslandStore } from "./state/islandStore.ts";
import type { usePanelStore } from "./state/panelStore.ts";
import type { resetLumilioSession } from "./state/resetSession.ts";
import type { saveAgentSession } from "./state/chatSessionPersistence.ts";
import type { useBrowseSelectionContext } from "../assets/flows/browse/useBrowseSelectionContext.ts";
import type { useViewerContextContributor } from "../assets/flows/viewer/useViewerContextContributor.ts";
import type { useContextStore, useDockStore } from "../../lib/assistant/index.ts";
