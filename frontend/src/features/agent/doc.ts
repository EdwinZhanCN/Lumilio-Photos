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
 * {@link resume}, {@link stop}); there is no Server history, as in web/. The
 * island and the panel share one composer, {@link PromptField}: `/` picks a mode
 * and `@` mentions candidates from {@link createMentionSources}. A result card
 * ({@link WidgetCard}) keeps its own view; pins live on the Server.
 *
 * ## Flows
 *
 * ```mermaid
 * flowchart LR
 *   Island --> PromptField
 *   AgentPanel --> PromptField
 *   PromptField --> send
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
 * session, run status, chunks, interrupts, receipts and `widget_show` results.
 * {@link effectStatus} and {@link cancelRun} wrap the effect and cancel routes.
 * Widgets read `/agent/refs/{id}` or `/agent/pins/{id}` and their assets; the
 * Pinboard lists, renames, re-views and deletes `/agent/pins`.
 *
 * @module
 */
import type { AgentPanel } from "./Panel";
import type { Island, PromptField } from "./Island";
import type { PinboardPage } from "./PinboardPage";
import type { TurnView } from "./TurnView";
import type { createMentionSources } from "./mentionSources";
import type { resume, send, stop, turns } from "./store";
import type { cancelRun, effectStatus, sseParser, streamAgent } from "./stream";
import type { ChatWidget, PinButton, WidgetCard } from "./widgets/WidgetCard";

export {};
