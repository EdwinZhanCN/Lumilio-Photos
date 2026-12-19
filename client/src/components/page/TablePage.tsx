// Table grammar: a page made of media (mirrors web/src/components/page/TablePage.tsx).
// One header row (or SelectionBar), optional filter chip toolbar, then the grid.
import { computed, Scroll, signal, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";

export interface TablePageProps {
  /** The one header row: a `PageHeader`. */
  header: JSX.Element;
  /** A `SelectionBar`; while set it replaces the header row. */
  selection?: JSX.Element | null;
  /** A row of removable filter chips under the header. Nothing else sits above the first photograph. */
  toolbar?: JSX.Element | null;
  /** The media grid (or cover tiles). */
  children?: JSX.Element;
  /**
   * `page` (default) scrolls the body here. `content` leaves scrolling to the
   * child, for a virtualised grid that owns its scroll container.
   */
  scroll?: "page" | "content";
  /** With `scroll="content"`: keep the page gutter around the child (a wall whose list does not pad itself). */
  inset?: boolean;
}

export function TablePage(props: TablePageProps) {
  const width = signal(1024);
  const compact = computed(() => width() < 640);
  const padX = () => (compact() ? "px-4" : "px-6");

  return (
    <View
      class="min-h-0 flex-1 bg-bg"
      onLayout={(e) => {
        if (e.bounds.size.width > 0) width.set(e.bounds.size.width);
      }}
    >
      <View class={`shrink-0 pb-3 pt-5 ${padX()}`}>
        <If when={Boolean(props.selection)} else={props.header}>
          {props.selection}
        </If>
      </View>
      <If when={Boolean(props.toolbar)}>
        <View class={`shrink-0 pb-3 ${padX()}`}>{props.toolbar}</View>
      </If>
      <If
        when={props.scroll === "content"}
        else={
          <Scroll class="min-h-0 flex-1">
            <View class={`pb-6 ${padX()}`}>{props.children}</View>
          </Scroll>
        }
      >
        <View class={`min-h-0 flex-1 ${props.inset ? padX() : ""}`}>{props.children}</View>
      </If>
    </View>
  );
}
