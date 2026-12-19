// The one layout of every entry page (mirrors web/src/features/auth/components/EntryShell.tsx):
// a centred column on `bg`, 360 px (480 px for first-run screens that carry
// more), no card and no shadow. It scrolls when the window is short.
import logo from "../logo.png";
import { t } from "nsh/i18n";
import { Image, Scroll, View, windowSize } from "nsh";
import type { JSX } from "nsh/jsx-runtime";

export function EntryColumn(props: { wide?: boolean; children?: JSX.Element }) {
  return (
    <Scroll class="min-h-0 flex-1 bg-bg">
      {/* web/'s EntryShell: centred across; down the window only from `sm` (640 px), top-aligned on a phone. */}
      <View web={{ element: "main" }} class={`min-h-full items-center px-4 py-12 ${windowSize().width >= 640 ? "justify-center" : ""}`}>
        <View class="w-full gap-6" style={{ maxWidth: props.wide ? 480 : 360 }}>
          <Image src={logo} class="size-10" role="image" accessibilityLabel={t("auth.common.logoAlt", { appName: t("app.name") })} />
          {props.children}
        </View>
      </View>
    </Scroll>
  );
}
