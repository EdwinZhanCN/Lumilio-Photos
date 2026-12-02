/**
 * The agent surfaces: the Search / Agent Island in the top bar and the
 * pieces of the assistant panel (composer, steps, approval). They share one
 * model, one picker, one set of chips, and one rim light, so a run looks the
 * same wherever it is watched. All copy comes from `AgentStringsProvider`.
 */
export {
  AgentIsland,
  type AgentIslandHandle,
  type AgentIslandProps,
  type AgentIslandSubmit,
} from "./AgentIsland";
export { AgentComposer, type AgentComposerProps, type AgentComposerState } from "./AgentComposer";
export { AgentSteps } from "./AgentSteps";
export { ApprovalCard, type ApprovalCardProps, type ApprovalState } from "./ApprovalCard";
export { AgentPicker, type AgentPickerItem } from "./AgentPicker";
export { FoldChips, type FoldChipItem } from "./FoldChips";
export { RimLight, useBoxRim, type RimGeometry, type RimMode } from "./RimLight";
export {
  AgentStringsProvider,
  defaultAgentStrings,
  useAgentStrings,
  type AgentStrings,
} from "./strings";
export {
  traceIcon,
  traceIconKey,
  type AgentContextItem,
  type AgentModeOption,
  type IslandMention,
  type IslandPhase,
  type IslandTraceBlock,
  type TraceKind,
  type TraceStatus,
  type TraceView,
} from "./model";
