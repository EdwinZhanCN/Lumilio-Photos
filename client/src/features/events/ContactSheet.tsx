// The cover of an Event: one large frame and up to three small ones chosen by
// the Server from different moments of it (docs/DESIGN.md, Contact sheets). It
// fills a 4:3 tile; with all four, every frame is square.
import { Image, View } from "nsh";
import { assetUrls } from "../../lib/assets";

const fill = { width: "100%", height: "100%", objectFit: "cover" } as const;
/** The width of the small column by how many frames stand in it. */
const COLUMN = [0, 1 / 2, 1 / 3, 1 / 4] as const;

export function ContactSheet(props: { frames: readonly string[] }) {
  const small = () => props.frames.slice(1, 4);
  return (
    <View testID="contact-sheet" class="h-full w-full flex-row gap-0.5" accessibilityElementsHidden>
      <View class="h-full min-w-0 flex-1">
        <If when={props.frames[0]}>{(id) => <Image src={assetUrls.thumbnail(id(), "medium")} style={fill} />}</If>
      </View>
      <If when={small().length > 0}>
        <View class="h-full gap-0.5" style={{ width: `${COLUMN[small().length]! * 100}%` }}>
          <Each of={small()} key={(id) => id}>
            {(id) => (
              <View class="min-h-0 w-full flex-1">
                <Image src={assetUrls.thumbnail(id(), "small")} style={fill} />
              </View>
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}
