import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Check, Copy } from "lucide-react";
import { Button, Dialog, Field, Input, SegmentedControl, Switch, Textarea } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { copyText } from "@/lib/clipboard";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { shareUrls } from "../../model/shareUrls";

export type ShareLinkCreateValues = {
  title: string;
  description?: string;
  expiresInDays: number;
  allowDownload: boolean;
  includeOriginals: boolean;
};

type CreatedShareLink = {
  token?: string;
};

export interface ShareLinkCreateModalProps<T extends CreatedShareLink> {
  open: boolean;
  onClose: () => void;
  defaultTitle?: string;
  isCreating: boolean;
  onCreate: (values: ShareLinkCreateValues) => Promise<T>;
  onCreated?: (link: T) => void;
  errorMessage?: string;
}

const EXPIRY_PRESETS = [7, 30, 90] as const;

/** Shared share-link form and one-time token result surface. */
export function ShareLinkCreateModal<T extends CreatedShareLink>({
  open,
  onClose,
  defaultTitle,
  isCreating,
  onCreate,
  onCreated,
  errorMessage,
}: ShareLinkCreateModalProps<T>): ReactNode {
  const { t } = useI18n();
  const showMessage = useMessage();
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [expiresInDays, setExpiresInDays] = useState<number>(30);
  const [allowDownload, setAllowDownload] = useState(false);
  const [includeOriginals, setIncludeOriginals] = useState(false);
  const [created, setCreated] = useState<T | null>(null);
  const [copied, setCopied] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setTitle(defaultTitle ?? "");
    setDescription("");
    setExpiresInDays(30);
    setAllowDownload(false);
    setIncludeOriginals(false);
    setCreated(null);
    setCopied(false);
    setFailure(null);
  }, [defaultTitle, open]);

  const canSubmit = title.trim().length > 0 && !isCreating;

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (!canSubmit) return;
    setFailure(null);
    try {
      const link = await onCreate({
        title: title.trim(),
        description: description.trim() || undefined,
        expiresInDays,
        allowDownload,
        includeOriginals: allowDownload && includeOriginals,
      });
      setCreated(link);
      onCreated?.(link);
    } catch (error) {
      console.error("Failed to create share link:", error);
      setFailure(
        localizeAPIProblem(
          error,
          t,
          errorMessage ?? t("share.create.error", "The link could not be created."),
        ),
      );
    }
  };

  const handleCopy = async () => {
    if (!created?.token) return;
    try {
      await copyText(shareUrls.publicShareUrl(created.token));
      setCopied(true);
      showMessage("success", t("share.create.copied", "Link copied"));
    } catch (error) {
      console.error("Failed to copy share link:", error);
      setFailure(t("share.create.copyError", "Could not copy the link."));
    }
  };

  const showingLink = Boolean(created?.token);

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
      size="sm"
      title={
        showingLink
          ? t("share.create.createdTitle", "Link created")
          : t("share.create.title", "Share")
      }
      description={
        showingLink
          ? t(
              "share.create.createdHint",
              "Copy this link now. It will not be shown again after you close this dialog.",
            )
          : undefined
      }
      hideCancel={showingLink}
      error={
        failure ? (
          <p role="alert" className="text-caption text-danger">
            {failure}
          </p>
        ) : undefined
      }
      primaryAction={
        showingLink
          ? { label: t("common.done", "Done"), onClick: onClose }
          : {
              label: t("share.create.submit", "Create link"),
              form: "create-share-link-form",
              type: "submit",
              pending: isCreating,
              disabled: !canSubmit,
            }
      }
    >
      {showingLink && created?.token ? (
        <Field label={t("share.create.linkLabel", "Link")}>
          <Input
            readOnly
            value={shareUrls.publicShareUrl(created.token)}
            onFocus={(event) => event.currentTarget.select()}
            trailing={
              <Button
                size="sm"
                variant="ghost"
                leadingIcon={copied ? <Check /> : <Copy />}
                onClick={() => void handleCopy()}
              >
                {copied ? t("common.copied", "Copied") : t("common.copy", "Copy")}
              </Button>
            }
          />
        </Field>
      ) : (
        <form id="create-share-link-form" onSubmit={handleSubmit} className="flex flex-col gap-4">
          <Field label={t("share.create.fields.title.label", "Title")} required>
            <Input
              placeholder={t("share.create.fields.title.placeholder", "Shared with family")}
              value={title}
              onChange={(event) => setTitle(event.target.value)}
            />
          </Field>
          <Field label={t("share.create.fields.description.label", "Description")}>
            <Textarea
              rows={3}
              value={description}
              onChange={(event) => setDescription(event.target.value)}
              placeholder={t(
                "share.create.fields.description.placeholder",
                "Add an optional note for the people receiving this link",
              )}
            />
          </Field>
          <Field label={t("share.create.fields.expiry.label", "Expires in")}>
            <SegmentedControl
              value={String(expiresInDays)}
              onValueChange={(value) => setExpiresInDays(Number(value))}
              options={EXPIRY_PRESETS.map((days) => ({
                value: String(days),
                label: t("share.create.fields.expiry.days", {
                  count: days,
                  defaultValue: "{{count}} days",
                }),
              }))}
            />
          </Field>
          <div className="flex flex-col gap-3 border-t border-border pt-4">
            <Switch
              checked={allowDownload}
              onCheckedChange={setAllowDownload}
              label={t("share.create.fields.allowDownload.label", "Allow download")}
            />
            {allowDownload ? (
              <Switch
                checked={includeOriginals}
                onCheckedChange={setIncludeOriginals}
                label={t("share.create.fields.includeOriginals.label", "Include originals")}
              />
            ) : null}
          </div>
        </form>
      )}
    </Dialog>
  );
}

export default ShareLinkCreateModal;
