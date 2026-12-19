// An area with its own left sub-navigation (mirrors web/src/components/page/AreaNav.tsx),
// built on nsh/base's SplitView with two NavStacks (sidebar and detail).
// Wide screens: sidebar locked to 224 px (w-56) with a full-height hairline border-r.
// Narrow screens (< 768 px): single-column drill-down controlled by columnVisibility.
import { computed, Scroll, Text, View, windowSize } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Icon, LabelText, Link, type IconName } from "lumilio-ui";
import { createNavStack, NavPage, NavStack, SplitView, type ColumnVisibility } from "lumilio-ui/layout";
import { motion } from "lumilio-ui/motion";

export interface AreaNavItem {
  id: string;
  to: string;
  label: string;
  icon?: IconName;
}

export interface AreaNavGroup {
  label: string;
  items: AreaNavItem[];
}

export interface AreaNavLayoutProps {
  /** Accessible name of the sub-navigation ("Settings"). */
  label: string;
  groups: AreaNavGroup[];
  /** The active section; none at the area's root. */
  activeId: string | null;
  /**
   * The area's own root, with no section chosen. On a phone the navigation is
   * then the whole page, a list to drill into; inside a section it gives way
   * to the section.
   */
  atIndex?: boolean;
  onNavigate: (to: string) => void;
  children?: JSX.Element;
}

const RAIL_WIDTH = { ideal: 224, min: 224, max: 224 } as const;

export function AreaNavLayout(props: AreaNavLayoutProps) {
  const compact = computed(() => windowSize().width < 768);
  const sidebarStack = createNavStack<string>(["rail"]);
  // Settings sections are siblings. Changing the URL replaces the detail
  // content without adding a history entry to either column's stack.
  const detailStack = createNavStack(["detail"]);

  const columnVisibility = computed<ColumnVisibility>(() =>
    compact() ? (props.atIndex ? "automatic" : "detailOnly") : "doubleColumn",
  );

  const renderRail = () => (
    <View
      web={{ element: "nav" }}
      testID={compact() ? undefined : "area-nav-rail"}
      accessibilityLabel={props.label}
      class={compact() ? "min-h-0 flex-1 bg-bg" : "min-h-0 flex-1 border-r border-border bg-bg"}
    >
      <Scroll class="min-h-0 flex-1">
        <View class={compact() ? "gap-px px-4 py-4" : "gap-px px-3 py-4"}>
          <Each of={props.groups} key={(group) => group.label}>
            {(group, groupIndex) => (
              <View class="gap-px">
                <LabelText class={`px-2 pb-1 ${groupIndex() === 0 ? "pt-0" : "pt-4"}`}>{group().label}</LabelText>
                <Each of={group().items} key={(item) => item.id}>
                  {(item) => {
                    const active = () => props.activeId === item().id;
                    return (
                      <Link
                        href={item().to}
                        label={item().label}
                        current={active()}
                        onPress={() => props.onNavigate(item().to)}
                        feedback={compact() ? "wash" : "none"}
                        class={
                          compact()
                            ? "min-h-11 flex-row items-center gap-2.5 rounded-md px-2 py-1.5"
                            : `group min-h-8 flex-row items-center gap-2.5 rounded-md px-2 py-1.5 ${motion.colors} ${
                                active() ? "bg-accent-soft" : "hover:bg-hover active:bg-active"
                              }`
                        }
                      >
                        <If when={Boolean(item().icon)}>
                          <View
                            class={`shrink-0 ${
                              compact()
                                ? "text-fg-muted"
                                : active()
                                  ? "text-accent-text"
                                  : "text-fg-muted group-hover:text-fg"
                            }`}
                          >
                            <Icon name={item().icon!} size={16} />
                          </View>
                        </If>
                        <Text
                          class={
                            compact()
                              ? "min-w-0 flex-1 text-sm text-fg"
                              : `min-w-0 flex-1 truncate text-sm ${
                                  active() ? "font-medium text-fg" : "text-fg-muted group-hover:text-fg"
                                }`
                          }
                        >
                          {item().label}
                        </Text>
                        <If when={compact()}>
                          <View class="shrink-0 text-fg-subtle">
                            <Icon name="lucide/chevron-right" size={14} />
                          </View>
                        </If>
                      </Link>
                    );
                  }}
                </Each>
              </View>
            )}
          </Each>
        </View>
      </Scroll>
    </View>
  );

  return (
    <View class="min-h-0 min-w-0 flex-1 bg-bg">
      <SplitView
        class="min-h-0 min-w-0 flex-1"
        columnVisibility={columnVisibility()}
        sidebarWidth={RAIL_WIDTH}
        onColumnVisibilityChange={({ columnVisibility: next }) => {
          if (compact() && !props.atIndex && next === "automatic") {
            props.onNavigate("/settings");
          }
        }}
        sidebar={
          <NavStack state={sidebarStack} class="min-h-0 flex-1">
            {() => (
              <NavPage contentBackground={false} class="min-h-0 flex-1 bg-bg">
                {renderRail()}
              </NavPage>
            )}
          </NavStack>
        }
        detail={
          <NavStack state={detailStack} class="min-h-0 flex-1">
            {() => (
              <NavPage contentBackground={false} class="min-h-0 flex-1 bg-bg">
                <If when={!props.atIndex}>
                  {props.children}
                </If>
              </NavPage>
            )}
          </NavStack>
        }
      />
    </View>
  );
}
