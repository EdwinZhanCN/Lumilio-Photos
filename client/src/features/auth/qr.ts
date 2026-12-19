// The authenticator QR, generated in JS from the otpauth URI (no network).
import qrcode from "qrcode-generator";

export function qrSource(uri: string): string {
  const qr = qrcode(0, "M");
  qr.addData(uri);
  qr.make();
  return "data:image/svg+xml;utf8," + encodeURIComponent(qr.createSvgTag({ cellSize: 4, margin: 2, scalable: true }));
}
