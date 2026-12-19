// An area with its own left sub-navigation (mirrors web/src/components/page/AreaNav.tsx).
// Wide screens: 224 px (w-56) rail with a full-height vertical hairline border-r.
// Narrow screens (< 768 px): a drill-down, as iOS Settings is. The area's root
// (`atIndex`) is the list of sections, full width; a section fills the area
// and the top bar's breadcrumb leads back.
import { computed, Scroll, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Icon, LabelText, Link, type IconName } from "lumilio-ui";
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
  /** The active section. */
  children?: JSX.Element;
}

export function AreaNavLayout(props: AreaNavLayoutProps) {
  const areaWidth = signal(1024);
  const compact = computed(() => areaWidth() < 768);

  return (
    <View
      class={compact() ? "min-h-0 min-w-0 flex-1 bg-bg" : "min-h-0 min-w-0 flex-1 flex-row bg-bg"}
      onLayout={(e) => {
        if (e.bounds.size.width > 0) areaWidth.set(e.bounds.size.width);
      }}
    >
      <If
        when={compact()}
        else={
          <View
            web={{ element: "nav" }}
            testID="area-nav-rail"
            accessibilityLabel={props.label}
            class="w-56 shrink-0 border-r border-border bg-bg"
          >
            <Scroll class="min-h-0 flex-1">
              <View class="gap-px px-3 py-4">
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
                              feedback="none"
                              class={`group min-h-8 flex-row items-center gap-2.5 rounded-md px-2 py-1.5 ${motion.colors} ${
                                active()
                                  ? "bg-accent-soft"
                                  : "hover:bg-hover active:bg-active"
                              }`}
                            >
                              <If when={Boolean(item().icon)}>
                                <View class={`shrink-0 ${active() ? "text-accent-text" : "text-fg-muted group-hover:text-fg"}`}>
                                  <Icon name={item().icon!} size={16} />
                                </View>
                              </If>
                              <Text
                                class={`min-w-0 flex-1 truncate text-sm ${active() ? "font-medium text-fg" : "text-fg-muted group-hover:text-fg"}`}
                              >
                                {item().label}
                              </Text>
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
        }
      >
        <If when={props.atIndex}>
          <View web={{ element: "nav" }} accessibilityLabel={props.label} class="min-h-0 flex-1 bg-bg">
            <Scroll class="min-h-0 flex-1">
              <View class="gap-px px-4 py-4">
                <Each of={props.groups} key={(group) => group.label}>
                  {(group, groupIndex) => (
                    <View class="gap-px">
                      <LabelText class={`px-2 pb-1 ${groupIndex() === 0 ? "pt-0" : "pt-4"}`}>{group().label}</LabelText>
                      <Each of={group().items} key={(item) => item.id}>
                        {(item) => (
                          <Link
                            href={item().to}
                            label={item().label}
                            current={props.activeId === item().id}
                            onPress={() => props.onNavigate(item().to)}
                            class="min-h-11 flex-row items-center gap-2.5 rounded-md px-2 py-1.5"
                          >
                            <If when={Boolean(item().icon)}>
                              <View class="shrink-0 text-fg-muted">
                                <Icon name={item().icon!} size={16} />
                              </View>
                            </If>
                            <Text class="min-w-0 flex-1 text-sm text-fg">{item().label}</Text>
                            <View class="shrink-0 text-fg-subtle">
                              <Icon name="lucide/chevron-right" size={14} />
                            </View>
                          </Link>
                        )}
                      </Each>
                    </View>
                  )}
                </Each>
              </View>
            </Scroll>
          </View>
        </If>
      </If>
      <If when={!(compact() && props.atIndex)}>
        <View class="min-h-0 min-w-0 flex-1">{props.children}</View>
      </If>
    </View>
  );
}
