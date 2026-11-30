import { memo } from "react";
import { Field, Input, Select } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import type { FilenameOperator } from "../types";
import { SectionShell } from "./SectionShell";

interface FilenameSectionProps {
  locked: boolean;
  operator: FilenameOperator;
  onOperatorChange: (operator: FilenameOperator) => void;
  value: string;
  onValueChange: (value: string) => void;
}

export const FilenameSection = memo(function FilenameSection({
  locked,
  operator,
  onOperatorChange,
  value,
  onValueChange,
}: FilenameSectionProps) {
  const { t } = useI18n();

  return (
    <SectionShell
      title={t("assets.filterTool.filenameSection.title")}
      active={value.trim() !== ""}
      onClear={() => onValueChange("")}
      locked={locked}
    >
      <div className="flex flex-col gap-2">
        <Select
          size="sm"
          aria-label={t("assets.filterTool.filenameSection.title")}
          disabled={locked}
          value={operator}
          onValueChange={(next) => onOperatorChange(next as FilenameOperator)}
          options={[
            { value: "contains", label: t("assets.filterTool.filenameSection.contains") },
            { value: "matches", label: t("assets.filterTool.filenameSection.matches") },
            { value: "starts_with", label: t("assets.filterTool.filenameSection.starts_with") },
            { value: "ends_with", label: t("assets.filterTool.filenameSection.ends_with") },
          ]}
        />
        <Input
          size="sm"
          type="text"
          aria-label={t("assets.filterTool.filenameSection.placeholder")}
          placeholder={t("assets.filterTool.filenameSection.placeholder")}
          disabled={locked}
          value={value}
          onChange={(event) => onValueChange(event.target.value)}
        />
      </div>
    </SectionShell>
  );
});

interface DateSectionProps {
  locked: boolean;
  from: string;
  onFromChange: (value: string) => void;
  to: string;
  onToChange: (value: string) => void;
}

export const DateSection = memo(function DateSection({
  locked,
  from,
  onFromChange,
  to,
  onToChange,
}: DateSectionProps) {
  const { t } = useI18n();

  return (
    <SectionShell
      title={t("assets.filterTool.dateSection.title")}
      active={Boolean(from || to)}
      onClear={() => {
        onFromChange("");
        onToChange("");
      }}
      locked={locked}
    >
      <div className="grid grid-cols-2 gap-2">
        <Field label={t("assets.filterTool.dateSection.from")}>
          <Input
            size="sm"
            type="date"
            value={from}
            disabled={locked}
            onChange={(event) => onFromChange(event.target.value)}
          />
        </Field>
        <Field label={t("assets.filterTool.dateSection.to")}>
          <Input
            size="sm"
            type="date"
            value={to}
            disabled={locked}
            onChange={(event) => onToChange(event.target.value)}
          />
        </Field>
      </div>
    </SectionShell>
  );
});
