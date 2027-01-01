// The top of a desktop window on the screens with no bar of their own: room
// for the system's window controls, and a place to drag the window by. The
// system draws no title bar (nsh.json `window`). Nothing on the web.
import { View } from "nsh";
import { titleBar } from "nsh/desktop";

export function WindowStrip() {
  return (
    <If when={titleBar().height > 0}>
      <View testID="window-strip" desktop={{ windowDrag: true }} class="shrink-0" style={{ height: titleBar().height }} />
    </If>
  );
}
