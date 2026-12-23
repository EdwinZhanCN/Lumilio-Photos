/**
 * # Agent
 *
 * The Agent owns Lumilio Agent on nsh: the island in the top bar, the panel at
 * the right edge, the turns of one conversation, the results it shows, and the
 * Pinboard of pinned results. It reads the catalog only through the Server's
 * Agent API; albums, assets and music stay with their features, which it opens
 * through the Shell's navigation.
 *
 * ## State
 *
 * {@link turns} holds the session's turns in module state ({@link send},
 * {@link resume}, {@link stop}); there is no Server history, as in web/. Both
 * surfaces are drawn by `lumilio-ui/agent` with copy from
 * {@link LumilioAgentStrings}: the {@link Island} is its Search / Agent Island
 * and the {@link AgentPanel} its AgentComposer, AgentSteps and ApprovalCard.
 * {@link islandTrace} reads a turn as the steps both draw. Each shows Lumi,
 * posed by what the Agent is doing; {@link turnSucceeded} says which runs it
 * celebrates. Both show the
 * answer as Markdown (AgentMarkdown, on TextView), formatted as it streams;
 * {@link openReplyLink} opens a link's app path through the Shell's
 * navigation and a web page outside the app. Both composers
 * offer the same `/` modes ({@link modeOptions}) and `@` candidates
 * ({@link loadMentionCandidates}, from {@link createMentionSources}). The
 * island stays a search field until the Server says the Agent is ready
 * ({@link agentAvailable}). The panel reads {@link availability} again when
 * it opens and every 5 s while open; while the Agent is not ready it says why
 * in one sentence, linking an administrator to Settings → AI. A result card
 * ({@link WidgetCard}) keeps its own view; pins live on the Server.
 *
 * Browse selection and the viewer each own a contribution in
 * src/lib/agent/contextStore.ts. Both composers read the same chips.
 * Removing a chip drops it until the next send, or until its contributor
 * offers something else (another selection, the next photo). A turn keeps
 * a copy of the submitted IDs. A new conversation keeps mounted
 * contributors, dropped chips and the composer's draft. Leaving the
 * signed-in shell clears the session: turns, contributions, `@` candidates,
 * the panel and the island's mode. The docked width persists locally.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   Island --> send
 *   AgentPanel --> send
 *   Island --> islandTrace
 *   send --> streamAgent
 *   streamAgent --> TurnView
 *   TurnView --> ChatWidget
 *   ChatWidget --> PinButton
 *   PinButton --> PinboardPage
 * ```
 *
 * ## Data
 *
 * {@link streamAgent} reads the chat and resume SSE streams ({@link sseParser}):
 * session, run status, chunks, interrupts, receipts, `tool_execution` steps
 * and `widget_show` results.
 * {@link effectStatus} and {@link cancelRun} wrap the effect and cancel routes.
 * Widgets read `/agent/refs/{id}` or `/agent/pins/{id}` and their assets; the
 * Pinboard lists, renames, re-views and deletes `/agent/pins`.
 *
 * @module
 */
import type { AgentPanel } from "./Panel";
import type { Island } from "./Island";
import type { agentAvailable, availability, loadMentionCandidates, modeOptions } from "./composer";
import type { LumilioAgentStrings } from "./strings";
import type { islandTrace, turnSucceeded } from "./trace";
import type { PinboardPage } from "./PinboardPage";
import type { TurnView } from "./TurnView";
import type { createMentionSources } from "./mentionSources";
import type { openReplyLink, resume, send, stop, turns } from "./store";
import type { cancelRun, effectStatus, sseParser, streamAgent } from "./stream";
import type { ChatWidget, PinButton, WidgetCard } from "./widgets/WidgetCard";

export {};
