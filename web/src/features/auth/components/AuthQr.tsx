import { useEffect, useState } from "react";
import QRCode from "qrcode";
import { Skeleton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

/** The authenticator QR code: dark on white in both themes so scanners read it. */
export function AuthQr({ value, size = 168 }: { value: string; size?: number }) {
  const { t } = useI18n();
  const [dataUrl, setDataUrl] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    if (!value) {
      setDataUrl(null);
      return;
    }
    QRCode.toDataURL(value, {
      errorCorrectionLevel: "M",
      margin: 1,
      width: size * 2,
      color: { dark: "#111111", light: "#ffffff" },
    })
      .then((url) => {
        if (!cancelled) setDataUrl(url);
      })
      .catch(() => {
        if (!cancelled) setDataUrl(null);
      });
    return () => {
      cancelled = true;
    };
  }, [value, size]);

  return dataUrl ? (
    <img
      src={dataUrl}
      alt={t("auth.mfa.qrAlt", { defaultValue: "Authenticator QR code" })}
      width={size}
      height={size}
      className="rounded-md border border-border"
    />
  ) : (
    <Skeleton className="size-42 rounded-md" />
  );
}
