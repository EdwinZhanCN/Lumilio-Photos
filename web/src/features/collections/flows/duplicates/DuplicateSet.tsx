import { useState, type KeyboardEvent } from "react";
import { Alert, Badge, Button, ConfirmDialog } from "@lumilio/ui";
import { DefinitionList } from "@/components/ledger";
import { useMessage } from "@/features/notifications";
import { assetUrls } from "@/lib/assets/assetUrls";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import type { DuplicateAsset, DuplicateGroup, DuplicateStatus } from "@/lib/duplicates/types";
import { formatBytes } from "@/lib/utils/formatters";
import { useDismissDuplicateGroup, useMergeDuplicateGroup } from "../../api/useDuplicates";
import { candidateFacts, differingFacts, type CandidateFacts } from "./candidateFacts";

const IMAGE_HEIGHT = 200;

export interface DuplicateSetProps {
  group: DuplicateGroup;
  status: DuplicateStatus;
  /** The name of the Repository the set lives in, when it is known. */
  repositoryName: string | null;
}

interface CandidateProps {
  member: DuplicateAsset;
  facts: CandidateFacts;
  differing: ReturnType<typeof differingFacts>;
  status: DuplicateStatus;
  disabled: boolean;
  onKeep: (assetId: string) => void;
}

/** One candidate: its picture at the set's common height, then its facts beneath. */
function Candidate({ member, facts, differing, status, disabled, onKeep }: CandidateProps) {
  const { t, i18n } = useI18n();
  const asset = member.asset;
  const assetId = asset?.asset_id;
  const name = asset?.original_filename ?? assetId ?? "";
  const aspect = asset?.width && asset?.height ? asset.width / asset.height : 4 / 3;
  const imageWidth = Math.round(IMAGE_HEIGHT * aspect);
  const columnWidth = Math.min(Math.max(imageWidth, 192), 360);

  // Identical facts stay readable but quiet; nothing is highlighted by colour.
  const fact = (key: keyof CandidateFacts, value: string | null, node?: React.ReactNode) =>
    value === null && !node ? null : (
      <span className={differing.has(key) ? undefined : "text-fg-subtle"}>{node ?? value}</span>
    );

  const handleKey = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Enter" && event.target === event.currentTarget && assetId && !disabled) {
      event.preventDefault();
      onKeep(assetId);
    }
  };

  const resolvedBadge =
    status === "merged" && member.role === "keeper" ? (
      <Badge>{t("duplicates.candidate.kept", "Kept")}</Badge>
    ) : status === "merged" && member.role === "duplicate" ? (
      <Badge>{t("duplicates.candidate.trashed", "Moved to Trash")}</Badge>
    ) : null;

  return (
    <div
      role="group"
      aria-label={name}
      tabIndex={status === "pending" ? 0 : undefined}
      onKeyDown={status === "pending" ? handleKey : undefined}
      className="flex shrink-0 flex-col gap-3 rounded-sm"
      style={{ width: columnWidth }}
    >
      <div className="bg-bg-sunken" style={{ width: imageWidth, height: IMAGE_HEIGHT }}>
        {assetId ? (
          <img
            src={assetUrls.getThumbnailUrl(assetId, "medium")}
            alt=""
            loading="lazy"
            draggable={false}
            className="h-full w-full rounded-none object-cover"
          />
        ) : null}
      </div>
      <div className="flex min-w-0 flex-col gap-1">
        <p className="truncate text-body font-medium" title={name}>
          {name}
        </p>
        {resolvedBadge ? <div>{resolvedBadge}</div> : null}
      </div>
      <DefinitionList
        labelWidth={80}
        items={[
          {
            label: t("duplicates.fact.resolution", "Resolution"),
            value: fact("resolution", facts.resolution),
          },
          { label: t("duplicates.fact.size", "Size"), value: fact("size", facts.size) },
          {
            label: t("duplicates.fact.format", "Format"),
            value: facts.format
              ? fact("format", facts.format, <Badge>{facts.format}</Badge>)
              : null,
          },
          {
            label: t("duplicates.fact.date", "Date"),
            value: facts.date
              ? fact(
                  "date",
                  null,
                  facts.date.toLocaleDateString(i18n.resolvedLanguage || i18n.language, {
                    dateStyle: "medium",
                  }),
                )
              : null,
          },
          {
            label: t("duplicates.fact.repository", "Repository"),
            value: fact("repository", facts.repository),
          },
        ]}
      />
      {status === "pending" ? (
        <Button
          variant="outline"
          size="sm"
          fullWidth
          disabled={disabled || !assetId}
          onClick={() => assetId && onKeep(assetId)}
        >
          {t("duplicates.keepThis", "Keep this one")}
        </Button>
      ) : null}
    </div>
  );
}

/** One set: its candidates side by side at equal height, then keep one or dismiss the set. */
export function DuplicateSet({ group, status, repositoryName }: DuplicateSetProps) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const merge = useMergeDuplicateGroup();
  const dismiss = useDismissDuplicateGroup();
  const [keeperId, setKeeperId] = useState<string | null>(null);

  const members = group.assets ?? [];
  const groupId = group.group_id ?? "";
  const busy = merge.isPending || dismiss.isPending;
  const unknown = t("home.errors.unknown", "An unknown error occurred.");

  const facts = members.map((member) => candidateFacts(member, repositoryName));
  const differing = differingFacts(facts);
  const trashCount = Math.max(members.length - 1, 0);

  const methodLabel =
    group.method === "exact"
      ? t("duplicates.method.exact", "Exact duplicate")
      : group.method === "mixed"
        ? t("duplicates.method.mixed", "Exact and similar")
        : t("duplicates.method.phash", "Visually similar");

  const keepName =
    members.find((member) => member.asset?.asset_id === keeperId)?.asset?.original_filename ?? "";

  const confirmKeep = async () => {
    if (!groupId || !keeperId) return;
    try {
      const result = await merge.mutateAsync({ groupId, body: { keeper_asset_id: keeperId } });
      setKeeperId(null);
      showMessage(
        "success",
        t("duplicates.keep.done", {
          count: trashCount,
          size: formatBytes(result.recovered_bytes ?? 0, 1),
          defaultValue: "Kept one and moved {{count}} to Trash, freeing {{size}}.",
        }),
      );
    } catch {
      // The failure is shown inside the dialog, which stays open for a retry.
    }
  };

  const dismissSet = async () => {
    if (!groupId) return;
    try {
      await dismiss.mutateAsync({ groupId });
      showMessage("success", t("duplicates.dismiss.done", "The set was dismissed."));
    } catch (err) {
      showMessage(
        "error",
        t("duplicates.dismiss.failed", {
          message: localizeAPIProblem(err, t, unknown),
          defaultValue: "The set could not be dismissed. {{message}}",
        }),
      );
    }
  };

  return (
    <article className="flex flex-col gap-3 border-t border-border pt-5 first:border-t-0 first:pt-0">
      <header className="flex min-h-7 items-center gap-3">
        <Badge>{methodLabel}</Badge>
        <span className="text-caption text-fg-subtle">
          {t("duplicates.set.assets", {
            count: members.length,
            defaultValue: "{{count}} assets",
          })}
        </span>
        {status === "pending" ? (
          <Button
            variant="ghost"
            size="sm"
            className="ml-auto"
            pending={dismiss.isPending}
            disabled={busy}
            onClick={dismissSet}
          >
            {t("duplicates.dismiss.action", "Dismiss set")}
          </Button>
        ) : null}
      </header>
      <div className="flex gap-4 overflow-x-auto pb-1">
        {members.map((member, index) => (
          <Candidate
            key={member.asset?.asset_id ?? index}
            member={member}
            facts={facts[index]}
            differing={differing}
            status={status}
            disabled={busy}
            onKeep={setKeeperId}
          />
        ))}
      </div>
      <ConfirmDialog
        open={keeperId !== null}
        onOpenChange={(open) => {
          if (!open) {
            setKeeperId(null);
            merge.reset();
          }
        }}
        title={t("duplicates.keep.title", {
          count: trashCount,
          defaultValue: "Move {{count}} assets to Trash?",
        })}
        description={t("duplicates.keep.description", {
          name: keepName,
          defaultValue:
            "{{name}} stays where it is. The other assets of this set move to the Trash of their Repository.",
        })}
        confirmLabel={t("duplicates.keep.confirm", {
          count: trashCount,
          defaultValue: "Move {{count}} assets to Trash",
        })}
        tone="danger"
        pending={merge.isPending}
        onConfirm={confirmKeep}
        error={
          merge.isError ? (
            <Alert tone="danger">
              {t("duplicates.keep.failed", {
                message: localizeAPIProblem(merge.error, t, unknown),
                defaultValue: "The set could not be merged. {{message}}",
              })}
            </Alert>
          ) : undefined
        }
      />
    </article>
  );
}
