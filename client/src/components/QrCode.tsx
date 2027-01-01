// A QR code, generated in JS (no network): dark on white in both themes so
// scanners read it.
import { Image, View } from "nsh";
import qrcode from "qrcode-generator";

function qrSource(value: string): string {
  const qr = qrcode(0, "M");
  qr.addData(value);
  qr.make();
  return "data:image/svg+xml;utf8," + encodeURIComponent(qr.createSvgTag({ cellSize: 4, margin: 2, scalable: true }));
}

export function QrCode(props: { value: string; label: string; size?: number }) {
  const size = () => props.size ?? 168;
  return (
    // A named image (nsh's Image takes no image role; as RouteStrip).
    <View role="image" accessibilityLabel={props.label} class="shrink-0 overflow-hidden rounded-md border border-border" style={{ width: size(), height: size() }}>
      <Image src={qrSource(props.value)} style={{ width: "100%", height: "100%" }} />
    </View>
  );
}
