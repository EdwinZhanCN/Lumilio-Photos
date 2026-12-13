import { memo } from "react";
import { SegmentedControl, Select } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import type { MediaComposition, StackKind, StackMembership } from "../../../../model/filter";
import type { MediaTypeFilter } from "../types";
import { SectionShell } from "./SectionShell";

interface ChoiceOption<Value extends string> {
  key: Value;
  label: string;
}

/** The value a choice control holds while nothing is chosen: "All". */
const ALL = "all";

/** One line, never wraps, never clips: the right shape for long labels. */
function ChoiceSelect<Value extends string>({
  options,
  value,
  onValueChange,
  locked,
  allLabel,
  ariaLabel,
}: {
  options: ChoiceOption<Value>[];
  value: Value | undefined;
  onValueChange: (value: Value | undefined) => void;
  locked: boolean;
  allLabel: string;
  ariaLabel: string;
}) {
  return (
    <Select
      size="sm"
      aria-label={ariaLabel}
      disabled={locked}
      value={value ?? ALL}
      onValueChange={(next) => onValueChange(next === ALL ? undefined : (next as Value))}
      options={[
        { value: ALL, label: allLabel },
        ...options.map((o) => ({ value: o.key, label: o.label })),
      ]}
    />
  );
}

interface TypeSectionProps {
  locked: boolean;
  value: MediaTypeFilter | undefined;
  onValueChange: (value: MediaTypeFilter | undefined) => void;
}

export const TypeSection = memo(function TypeSection({
  locked,
  value,
  onValueChange,
}: TypeSectionProps) {
  const { t } = useI18n();
  const title = t("assets.filterTool.typeSection.title", "Type");

  return (
    <SectionShell title={title} locked={locked}>
      <ChoiceSelect
        locked={locked}
        value={value}
        onValueChange={onValueChange}
        ariaLabel={title}
        allLabel={t("assets.filterTool.common.all", "All")}
        options={[
          { key: "PHOTO", label: t("assets.typeSwitch.photos", "Photos") },
          { key: "VIDEO", label: t("assets.typeSwitch.videos", "Videos") },
          { key: "AUDIO", label: t("assets.typeSwitch.audio", "Audio") },
        ]}
      />
    </SectionShell>
  );
});

interface CompositionSectionProps {
  locked: boolean;
  value: MediaComposition | undefined;
  onValueChange: (value: MediaComposition | undefined) => void;
}

export const CompositionSection = memo(function CompositionSection({
  locked,
  value,
  onValueChange,
}: CompositionSectionProps) {
  const { t } = useI18n();
  const title = t("assets.filterTool.compositionSection.title", "Media composition");

  return (
    <SectionShell title={title} locked={locked}>
      <ChoiceSelect
        locked={locked}
        value={value}
        onValueChange={onValueChange}
        ariaLabel={title}
        allLabel={t("assets.filterTool.common.all", "All")}
        options={[
          {
            key: "contains_raw",
            label: t("assets.filterTool.compositionSection.contains_raw", "Contains RAW"),
          },
          {
            key: "jpeg_raw",
            label: t("assets.filterTool.compositionSection.jpeg_raw", "JPEG + RAW"),
          },
          {
            key: "raw_unpaired",
            label: t("assets.filterTool.compositionSection.raw_unpaired", "Unpaired RAW"),
          },
          { key: "no_raw", label: t("assets.filterTool.compositionSection.no_raw", "No RAW") },
          {
            key: "live_photo",
            label: t("assets.filterTool.compositionSection.live_photo", "Live Photo"),
          },
        ]}
      />
    </SectionShell>
  );
});

type StackChoice = "unstacked" | "stacked" | "burst" | "manual";

export interface StackSelection {
  membership?: StackMembership;
  kinds: StackKind[];
}

const STACK_SELECTIONS: Record<StackChoice, StackSelection> = {
  unstacked: { membership: "unstacked", kinds: [] },
  stacked: { membership: "stacked", kinds: [] },
  burst: { kinds: ["burst"] },
  manual: { kinds: ["manual"] },
};

const CLEARED_STACK_SELECTION: StackSelection = { kinds: [] };

/** Picking a single kind already implies "stacked", so both kinds selected reads as "all stacks". */
function toStackChoice(selection: StackSelection): StackChoice | undefined {
  if (selection.membership === "unstacked") return "unstacked";
  if (selection.kinds.length === 1) return selection.kinds[0];
  if (selection.membership === "stacked" || selection.kinds.length > 1) return "stacked";
  return undefined;
}

interface StackSectionProps {
  locked: boolean;
  value: StackSelection;
  onValueChange: (value: StackSelection) => void;
}

export const StackSection = memo(function StackSection({
  locked,
  value,
  onValueChange,
}: StackSectionProps) {
  const { t } = useI18n();
  const title = t("assets.filterTool.stackSection.title", "Grouping");

  return (
    <SectionShell title={title} locked={locked}>
      <ChoiceSelect
        locked={locked}
        value={toStackChoice(value)}
        onValueChange={(choice) =>
          onValueChange(choice ? STACK_SELECTIONS[choice] : CLEARED_STACK_SELECTION)
        }
        ariaLabel={title}
        allLabel={t("assets.filterTool.common.all", "All")}
        options={[
          { key: "unstacked", label: t("assets.filterTool.stackSection.unstacked", "Ungrouped") },
          { key: "stacked", label: t("assets.filterTool.stackSection.stacked", "All stacks") },
          { key: "burst", label: t("assets.filterTool.stackSection.burst", "Burst") },
          { key: "manual", label: t("assets.filterTool.stackSection.manual", "Manual stack") },
        ]}
      />
    </SectionShell>
  );
});

interface RatingSectionProps {
  locked: boolean;
  value: number | undefined;
  onValueChange: (value: number | undefined) => void;
}

export const RatingSection = memo(function RatingSection({
  locked,
  value,
  onValueChange,
}: RatingSectionProps) {
  const { t } = useI18n();
  const title = t("assets.filterTool.ratingSection.title");

  return (
    <SectionShell title={title} locked={locked}>
      <ChoiceSelect
        locked={locked}
        value={value === undefined ? undefined : String(value)}
        onValueChange={(next) => onValueChange(next === undefined ? undefined : Number(next))}
        ariaLabel={title}
        allLabel={t("assets.filterTool.common.all", "All")}
        options={[
          ...[5, 4, 3, 2, 1].map((rating) => ({
            key: String(rating),
            label: t("assets.filterTool.ratingSection.rating_n", { n: rating }),
          })),
          { key: "0", label: t("assets.filterTool.ratingSection.unrated_title") },
        ]}
      />
    </SectionShell>
  );
});

interface LikeSectionProps {
  locked: boolean;
  value: boolean | undefined;
  onValueChange: (value: boolean | undefined) => void;
}

export const LikeSection = memo(function LikeSection({
  locked,
  value,
  onValueChange,
}: LikeSectionProps) {
  const { t } = useI18n();

  return (
    <SectionShell title={t("assets.filterTool.likeSection.title")} locked={locked}>
      <SegmentedControl
        size="sm"
        disabled={locked}
        aria-label={t("assets.filterTool.likeSection.title")}
        value={value === undefined ? ALL : value ? "liked" : "unliked"}
        onValueChange={(next) => onValueChange(next === ALL ? undefined : next === "liked")}
        options={[
          { value: ALL, label: t("assets.filterTool.common.all", "All") },
          { value: "liked", label: t("assets.filterTool.likeSection.liked") },
          { value: "unliked", label: t("assets.filterTool.likeSection.unliked") },
        ]}
      />
    </SectionShell>
  );
});
