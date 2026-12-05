# Decision: AI is the Settings umbrella, the agent is Lumilio Agent, and Lumen Intelligence is a sidebar view

Status: implemented 2026-12-02 (owner). It amends section 5 of
[DESIGN.md](../../docs/DESIGN.md), the terminology registry in
[lumilio-frontend-i18n](../skills/lumilio-frontend-i18n/SKILL.md), and
[the island decision](2026-12-01-agent-island-and-panel.md).

## Problem

The same feature had three names. The panel, the island's copy, and the
Settings page said "Assistant / 助手"; the setting said "Lumilio Agent"; the
Settings page also held the Lumen capability switches. Lumen Intelligence, a
Workbench that shows what the models have made of the collection, sat in
Settings beside pages that configure things, and its Chinese label was
"Lumen 智能", a translation of a product name.

## Decision

- **AI is the umbrella.** The Settings page and its navigation entry are
  "AI" in both languages (`/settings/ai`, Media group, administrators only).
  It configures both AI capabilities: Lumilio Agent (provider, model) and the
  Lumen capability switches. AI never names one of the two.
- **The agent is Lumilio Agent.** The panel title is "Lumilio Agent"; "Agent"
  alone is used where the agent is already the subject ("Agent panel"); a
  prompt addresses it as "Ask Lumilio" / "向 Lumilio 提问". "Assistant" and
  "助手" are retired as product terms.
- **Lumen Intelligence is a view, not a setting.** It moved from
  `/settings/lumen` to `/lumen` and has its own sidebar row at the foot,
  above Utilities, for administrators (the route stays admin-only). Its name
  is never translated: "Lumen 智能" is retired.
- **One glyph.** The grease pencil is the `ai` icon (was `assistant`); it
  marks the island toggle, the panel, and Settings → AI.

## Consequences

- Code follows the product: `AgentPanel`, `AgentPanelView`, `LumilioIsland`
  (the feature's wrapper around the `ui/agent` `AgentIsland` primitive),
  `AISection`, `components/agent`, `lib/agent`, and the per-device key
  `lumilio.agent.panel`. "assistant" survives only as the LLM chat-message
  role (`role: "assistant"`, `isAssistantLast`), which is protocol, not copy.
- The retired `?tab=ml` / `?tab=capabilities` redirects now land on `/lumen`,
  and `?tab=ai` on `/settings/ai`. `/settings/assistant` and
  `/settings/lumen` existed only on `dev` and get no redirect.
- `task terminology:check` rejects "Lumen 智能" and "助手" in every scanned
  surface, and "assistant" in Markdown and translation catalogs (code keeps
  the protocol role). `productTerminology.test.ts` pins the three labels.
