// An Agent reply as Markdown (mirrors web/'s chat Markdown, Streamdown there):
// nsh/base's TextView in the app's body type and theme tokens, so bold,
// lists, code and links show formatted, never as their markers. A reply still
// arriving streams: syntax its end leaves open shows as if closed, and only
// the block being written is read again. Links are reported, never opened
// here: the app routes them (its own pages, the web).
import { TextView } from "nsh/base";

export interface AgentMarkdownProps {
  /** The reply as Markdown, as much of it as has arrived. */
  markdown: string;
  /** The reply is still arriving. */
  streaming?: boolean;
  /** A link was pressed: its URL as written (a path of the app, a web page, `#anchor`). */
  onLinkPress?: (url: string) => void;
}

export function AgentMarkdown(props: AgentMarkdownProps) {
  return (
    <TextView
      markdown={props.markdown}
      options={{ streaming: props.streaming === true }}
      selectable
      class="gap-3 text-sm text-fg"
      classes={{
        // A panel's scale: headings stay near the body size.
        heading: "font-semibold text-fg",
        heading1: "text-base",
        heading2: "text-sm",
        heading3: "text-sm",
        heading4: "text-sm",
        heading5: "text-sm",
        heading6: "text-sm",
        listMarker: "text-fg-muted",
        link: "text-accent-text",
        code: "bg-bg-sunken",
        codeBlock: "border-border bg-bg-sunken",
        blockquote: "border-border text-fg-muted",
        tableHeaderCell: "text-fg-muted",
      }}
      onLinkPress={({ url }) => props.onLinkPress?.(url)}
    />
  );
}
