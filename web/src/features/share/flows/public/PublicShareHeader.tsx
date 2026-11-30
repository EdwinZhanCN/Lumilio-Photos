import type { ReactNode } from "react";
import { Download } from "lucide-react";
import { Button } from "@lumilio/ui";
import { PageHeader } from "@/components/page";
import { useI18n } from "@/lib/i18n.tsx";

export interface PublicShareHeaderProps {
  title: string;
  description?: string;
  assetCount: number;
  expiresAt?: string;
  allowDownload: boolean;
  onDownloadAll: () => void;
  isDownloading?: boolean;
}

/**
 * The one header row of the public share: title, asset count after it, one
 * line of facts (the owner's note and the expiry), and Download when the
 * owner enabled it. The public API exposes no owner name, so none is shown.
 */
export function PublicShareHeader({
  title,
  description,
  assetCount,
  expiresAt,
  allowDownload,
  onDownloadAll,
  isDownloading = false,
}: PublicShareHeaderProps): ReactNode {
  const { t, i18n } = useI18n();

  const expiry = expiresAt
    ? t("share.public.header.expires", {
        date: new Date(expiresAt).toLocaleDateString(i18n.resolvedLanguage || i18n.language),
        defaultValue: "This link expires on {{date}}.",
      })
    : null;
  const facts = [description, expiry].filter(Boolean);

  return (
    <PageHeader
      title={title}
      count={assetCount}
      facts={
        facts.length > 0 ? (
          <>
            {facts.map((fact, index) => (
              <span key={index} className="block">
                {fact}
              </span>
            ))}
          </>
        ) : undefined
      }
      actions={
        allowDownload ? (
          <Button
            variant="ink"
            leadingIcon={<Download />}
            pending={isDownloading}
            onClick={onDownloadAll}
          >
            {t("share.public.header.downloadAll", "Download")}
          </Button>
        ) : undefined
      }
    />
  );
}

export default PublicShareHeader;
