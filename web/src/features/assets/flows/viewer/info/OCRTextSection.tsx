import { useEffect, useMemo, useState } from "react";
import { Check, Copy, RefreshCw } from "lucide-react";
import { Link } from "react-router-dom";
import { Alert, Button, Skeleton } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { copyText } from "@/lib/clipboard";
import { useI18n } from "@/lib/i18n.tsx";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import type { components } from "@/lib/http-commons/schema.d.ts";
import { InfoSection } from "./InfoParts";

type OCRResult = components["schemas"]["dto.AssetOCRResultDTO"];

interface OCRTextSectionProps {
  result?: OCRResult;
  isLoading: boolean;
  error: unknown;
  onRetry: () => void;
}

export function OCRTextSection({ result, isLoading, error, onRetry }: OCRTextSectionProps) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const [copied, setCopied] = useState(false);
  const lines = useMemo(
    () =>
      (result?.text_items ?? [])
        .map((item) => item.text_content ?? "")
        .filter((line) => line.trim().length > 0),
    [result?.text_items],
  );
  const copyValue = lines.join("\n");
  const regionCount = result?.total_count ?? result?.text_items?.length ?? 0;

  useEffect(() => {
    setCopied(false);
  }, [copyValue]);

  const handleCopy = async () => {
    if (!copyValue) return;
    try {
      await copyText(copyValue);
      setCopied(true);
    } catch {
      setCopied(false);
      showMessage("error", t("common.copyFailed", { defaultValue: "Copy failed." }));
    }
  };

  return (
    <InfoSection
      id="asset-ocr-title"
      label={t("assets.ocr.title", "OCR Text Recognition")}
      trailing={
        <span className="flex shrink-0 items-center gap-2">
          {result && (
            <span className="text-caption text-fg-subtle">
              {t("assets.ocr.regions", {
                count: regionCount,
                defaultValue: "{{count}} text regions",
              })}
            </span>
          )}
          {copyValue && (
            <Button
              size="sm"
              variant="ghost"
              leadingIcon={copied ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
              onClick={handleCopy}
            >
              {copied
                ? t("common.copied", { defaultValue: "Copied" })
                : t("common.copy", { defaultValue: "Copy" })}
            </Button>
          )}
        </span>
      }
    >
      {isLoading ? (
        <div
          role="status"
          aria-label={t("assets.ocr.loading", "Loading OCR Text Recognition result")}
          className="flex flex-col gap-2 py-1"
        >
          <Skeleton className="h-3 w-full" />
          <Skeleton className="h-3 w-4/5" />
        </div>
      ) : error ? (
        <Alert
          tone="danger"
          action={
            <Button size="sm" leadingIcon={<RefreshCw aria-hidden="true" />} onClick={onRetry}>
              {t("common.retry", { defaultValue: "Retry" })}
            </Button>
          }
        >
          {localizeAPIProblem(
            error,
            t,
            t("assets.ocr.loadFailed", "OCR Text Recognition result could not be loaded."),
          )}
        </Alert>
      ) : !result ? (
        <p className="text-body text-fg-muted">
          <span>
            {t("assets.ocr.unavailable", "No stored OCR Text Recognition result is available.")}
          </span>{" "}
          <Link
            to="/settings/processing"
            className="text-accent-text underline-offset-2 hover:underline"
          >
            {t("assets.info.openProcessing", "Open Processing")}
          </Link>
        </p>
      ) : lines.length === 0 ? (
        <p className="text-body text-fg-muted">
          {t("assets.ocr.empty", "No text was recognized.")}
        </p>
      ) : (
        <ol className="flex flex-col gap-1.5 text-body">
          {lines.map((line, index) => (
            <li key={`${index}:${line}`} className="break-words whitespace-pre-wrap">
              {line}
            </li>
          ))}
        </ol>
      )}
    </InfoSection>
  );
}
