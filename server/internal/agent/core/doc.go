// Package core runs the Lumilio Agent.
//
// [AgentService] owns conversation threads and runs: [AgentService.AskAgent]
// starts a model run in a mode (organize, analyze, review, curate) whose tool
// set is fixed by the [ToolRegistry]; [AgentService.ResumeAgent] continues
// after an interrupt; runs are cancelled through the process-local
// [RunRegistry]. Progress, tool execution, and widget data reach the browser
// as [SideChannelEvent] envelopes.
//
// Tools never return asset data to the model; they produce references (see
// [server/internal/agent/ref]). Mutating tools are effects: the
// [EffectRuntime] prepares a pending effect, the user confirms or rejects it,
// and [EffectRuntime.Commit] applies it with its receipt in one catalog
// transaction.
//
// Every read the Agent, ref hydration, injection, and live-pin replay make
// goes through an [AuthorizedLibrary] bound to one owner. It answers the
// Agent's own types ([Asset], [AssetPeek], [OCRText], [MusicTrack], the
// lookup matches, and so on), mapped from catalog rows by unexported
// functions, and takes an [AssetFilter] rather than query parameters.
//
// Confirmation checkpoints are timestamped catalog rows keyed by user and
// thread. Resume creates a prepared_resume run outside the one-active-run
// index, then — only after Eino accepts the checkpoint — atomically completes
// the awaiting run, activates the replacement, and repoints the thread. The
// browser E2E stack exercises this end to end against a keyless, deterministic
// agent-model-fixture at the Ollama boundary.
package core
