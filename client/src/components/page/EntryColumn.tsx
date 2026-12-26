// The frame of the entry pages (sign-in, register, MFA, first run): one
// column, 360 px (480 px for first-run steps that hold more), no card and no
// shadow, that scrolls when the window is short. Light Table centres it on the
// page under the mark; Lumi puts a tile beside it.
import logo from "../logo.png";
import { t } from "nsh/i18n";
import { Image, Scroll, Text, View, windowSize } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { headingFace, isLumi, partClass, pileArt, printsArt, type TilePart } from "lumilio-ui";

export interface EntryColumnProps {
  wide?: boolean;
  /** The first-run step, from 1. */
  step?: number;
  children?: JSX.Element;
}

export function EntryColumn(props: EntryColumnProps) {
  return (
    <If when={isLumi()} else={<LightTableEntry {...props} />}>
      <LumiEntry {...props} />
    </If>
  );
}

const Logo = () => <Image src={logo} class="size-10" role="image" accessibilityLabel={t("auth.common.logoAlt", { appName: t("app.name") })} />;
const columnWidth = (wide?: boolean) => ({ maxWidth: wide ? 480 : 360 });

function LightTableEntry(props: EntryColumnProps) {
  return (
    <Scroll class="min-h-0 flex-1 bg-bg">
      {/* web/'s EntryShell: centred across; down the window only from `sm` (640 px), top-aligned on a phone. */}
      <View web={{ element: "main" }} class={`min-h-full items-center px-4 py-12 ${windowSize().width >= 640 ? "justify-center" : ""}`}>
        <View class="w-full gap-6" style={columnWidth(props.wide)}>
          <Logo />
          {props.children}
        </View>
      </View>
    </Scroll>
  );
}

/** Each first-run step has its own colour; the other entry pages take the first. */
const STEP_PARTS: TilePart[] = ["assets", "collections", "music", "explore"];
/** From this window width the tile stands beside the column; below it, it is a low band above. */
const BESIDE = 900;

function LumiEntry(props: EntryColumnProps) {
  const beside = () => windowSize().width >= BESIDE;
  return (
    <View class={`min-h-0 flex-1 bg-bg ${beside() ? "flex-row p-3" : ""}`}>
      <If when={beside()}>
        <EntryTile step={props.step} tall />
      </If>
      <Scroll class="min-h-0 flex-1">
        <View web={{ element: "main" }} class={`min-h-full items-center px-4 ${beside() ? "justify-center py-8" : "py-4"}`}>
          <View class={`w-full ${beside() ? "gap-6" : "gap-4"}`} style={columnWidth(props.wide)}>
            <If when={!beside()}>
              <EntryTile step={props.step} width={Math.min(windowSize().width - 32, columnWidth(props.wide).maxWidth)} />
            </If>
            {props.children}
          </View>
        </View>
      </Scroll>
    </View>
  );
}

function EntryTile(props: { step?: number; tall?: boolean; width?: number }) {
  const part = () => STEP_PARTS[(props.step ?? 1) - 1] ?? "assets";
  const width = () => props.width ?? 440;
  const height = () => (props.tall ? 430 : 84);
  return (
    <View testID="entry-tile" class={`overflow-hidden rounded-lg ${partClass[part()].ground} ${props.tall ? "h-full justify-between" : ""}`} style={{ width: width() }}>
      <If when={props.tall}>
        <View class="flex-row items-center gap-2 p-6">
          <Logo />
          <Text class={`text-2xl ${headingFace()} ${partClass[part()].ink}`}>{t("app.name")}</Text>
        </View>
      </If>
      <Image src={(props.tall ? pileArt : printsArt)(part(), "idle", width(), height())} accessibilityElementsHidden fadeDuration={0} style={{ width: width(), height: height() }} />
    </View>
  );
}
