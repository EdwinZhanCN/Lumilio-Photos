// Workbench grammar: a page built around one object with panels docked to its
// edges (mirrors web/src/components/page/WorkbenchPage.tsx).
import { View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";

export type WorkbenchSurround = "black" | "canvas" | "page";

export interface WorkbenchPageProps {
  /** The object the page is built around; it fills the page. */
  children?: JSX.Element;
  /** The one thin bar. Closing all panels leaves only the object and this. */
  bar?: JSX.Element | null;
  /** A tool rail docked to the left edge. */
  leftRail?: JSX.Element | null;
  /** A `SidePanel` docked to the right edge; it pushes the object, never floats over it. */
  panel?: JSX.Element | null;
  /** A strip docked to the bottom edge (a filmstrip, a status sentence). */
  footer?: JSX.Element | null;
  /** Achromatic surround: `black` (viewer), `canvas` (Studio / Lumen), or `page`. */
  surround?: WorkbenchSurround;
  /** Only the object: the bar, rail, panel and footer step out (a viewer on its way out). */
  bare?: boolean;
}

const surroundClass: Record<WorkbenchSurround, string> = {
  black: "bg-media-black text-on-media",
  canvas: "bg-canvas text-fg",
  page: "bg-bg text-fg",
};

export function WorkbenchPage(props: WorkbenchPageProps) {
  const surround = () => props.surround ?? "page";
  return (
    <View class={`min-h-0 flex-1 ${surroundClass[surround()]}`}>
      <If when={Boolean(props.bar) && !props.bare}>
        <View class="shrink-0">{props.bar}</View>
      </If>
      <View class="min-h-0 flex-1 flex-row">
        <If when={Boolean(props.leftRail) && !props.bare}>
          <View class="shrink-0">{props.leftRail}</View>
        </If>
        <View class="relative min-h-0 min-w-0 flex-1">{props.children}</View>
        <If when={!props.bare}>{props.panel ?? null}</If>
      </View>
      <If when={Boolean(props.footer) && !props.bare}>
        <View class="shrink-0">{props.footer}</View>
      </If>
    </View>
  );
}
