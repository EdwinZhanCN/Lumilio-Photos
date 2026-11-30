import { MusicAgentResult } from "@/features/music";
import { useEffect, useRef } from "react";
import { TriangleAlert } from "lucide-react";
import { Badge, Spinner } from "@lumilio/ui";
import { Markdown } from "./markdown/Markdown";
import { ToolCallBlock } from "./blocks/ToolCallBlock";
import { ConfirmBlock } from "./blocks/ConfirmBlock";
import { InlineWidgetCard } from "../../modules/widgets/chrome/InlineWidgetCard";
import { useLumilioChatStore } from "../../state/chatStore";
import { useI18n } from "@/lib/i18n.tsx";
import type { AgentTurnSnapshot, Block, ChatMessage, WidgetBlock } from "../../model/chatTypes";

interface ChatMessagesProps {
  messages: ChatMessage[];
  isGenerating: boolean;
}

function BlockView({ block, isAnimating = false }: { block: Block; isAnimating?: boolean }) {
  switch (block.kind) {
    case "text":
      return (
        <Markdown
          content={block.markdown}
          isAnimating={isAnimating}
          className="text-body text-fg"
        />
      );
    case "tool":
      return <ToolCallBlock block={block} />;
    case "widget":
      return <WidgetBlockView block={block} />;
    case "confirm":
      return <ConfirmBlock block={block} />;
  }
}

function WidgetBlockView({ block }: { block: WidgetBlock }) {
  const { t } = useI18n();
  const threadId = useLumilioChatStore((state) => state.threadId);
  const sendMessage = useLumilioChatStore((state) => state.sendMessage);
  const disabled = useLumilioChatStore((state) => state.isGenerating || state.awaitingConfirmation);
  if (!threadId) return null;
  if (block.widget === "music_tracks")
    return (
      <MusicAgentResult
        key={`${threadId}:${block.refId}`}
        refId={block.refId}
        threadId={threadId}
        title={block.title}
        disabled={disabled}
        onSend={(prompt, assetIds) =>
          void sendMessage(prompt, {
            mode: "curate",
            context: [
              {
                id: `music:${block.refId}`,
                type: "selection",
                label: block.title || t("music.title"),
                assetIds,
              },
            ],
          })
        }
      />
    );
  return (
    <InlineWidgetCard
      refId={block.refId}
      threadId={threadId}
      widget={block.widget}
      count={block.count}
      title={block.title}
    />
  );
}

function TurnScope({ request }: { request: AgentTurnSnapshot }) {
  const { t } = useI18n();
  if (request.mode === "free" && request.context.length === 0 && request.mentions.length === 0) {
    return null;
  }
  return (
    <div
      className="mt-1.5 flex max-w-[80%] flex-wrap justify-end gap-1"
      role="group"
      aria-label={t("lumilio.turnScope.label", "Scope sent to the assistant")}
    >
      {request.mode !== "free" && (
        <Badge>{t(`lumilio.quickActions.${request.mode}.label`, request.mode)}</Badge>
      )}
      {request.context.map((item) => (
        <Badge key={`${item.type}:${item.id}`}>
          {item.label}
          <span className="font-normal text-fg-subtle tabular-nums">{item.count}</span>
        </Badge>
      ))}
      {request.mentions.map((mention) => (
        <Badge
          key={`${mention.type}:${mention.id}`}
          tone={mention.status === "dropped" ? "warning" : "neutral"}
          icon={mention.status === "dropped" ? <TriangleAlert aria-hidden /> : undefined}
          title={
            mention.status === "dropped"
              ? t("lumilio.turnScope.mentionDropped", {
                  defaultValue: "This mention was not available to the assistant ({{reason}})",
                  reason: mention.reason ?? "rejected",
                })
              : undefined
          }
        >
          {mention.label}
        </Badge>
      ))}
    </div>
  );
}

/** The conversation surface: user messages retain an immutable copy of the
 * mode, media scope, and entity bindings sent with that exact turn. */
export function ChatMessages({ messages, isGenerating }: ChatMessagesProps) {
  const { t } = useI18n();
  const endRef = useRef<HTMLDivElement>(null);
  const followLatestRef = useRef(true);

  useEffect(() => {
    const scrollContainer = endRef.current?.closest<HTMLElement>("[data-lumilio-chat-scroll]");
    if (!scrollContainer) return undefined;
    const updateFollow = () => {
      const distance =
        scrollContainer.scrollHeight - scrollContainer.scrollTop - scrollContainer.clientHeight;
      followLatestRef.current = distance < 96;
    };
    updateFollow();
    scrollContainer.addEventListener("scroll", updateFollow, { passive: true });
    return () => scrollContainer.removeEventListener("scroll", updateFollow);
  }, []);

  useEffect(() => {
    const last = messages[messages.length - 1];
    if (!followLatestRef.current && last?.role !== "user") return;
    const reduceMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    endRef.current?.scrollIntoView({ behavior: reduceMotion ? "auto" : "smooth" });
  }, [messages]);

  const last = messages[messages.length - 1];
  const showSpinner = isGenerating && last?.role === "assistant" && last.blocks.length === 0;

  return (
    <div
      className="mx-auto flex max-w-3xl flex-col gap-6 px-4 py-4"
      aria-live="polite"
      aria-relevant="additions text"
    >
      {messages.map((message, messageIndex) => {
        if (message.role === "user") {
          const text = message.blocks
            .map((block) => (block.kind === "text" ? block.markdown : ""))
            .join("");
          return (
            <div key={message.id} className="flex flex-col items-end">
              <div className="max-w-[80%] rounded-lg bg-bg-sunken px-3 py-2 text-body whitespace-pre-wrap text-fg">
                {text}
              </div>
              {message.request && <TurnScope request={message.request} />}
            </div>
          );
        }

        const isLastMessage = messageIndex === messages.length - 1;
        return (
          <div key={message.id} className="w-full">
            {message.blocks.map((block) => (
              <BlockView key={block.id} block={block} isAnimating={isGenerating && isLastMessage} />
            ))}
            {message.status === "stopped" && (
              <div className="mt-2 text-caption text-fg-subtle">
                {t("lumilio.messages.stopped", "Stopped")}
              </div>
            )}
          </div>
        );
      })}

      {showSpinner && (
        <div className="flex items-center gap-2 text-body text-fg-muted">
          <Spinner size={16} label={null} />
          <span>{t("lumilio.messages.thinking")}</span>
        </div>
      )}
      <div ref={endRef} />
    </div>
  );
}
