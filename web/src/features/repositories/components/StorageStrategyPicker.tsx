import { Alert, Field, RadioGroup } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

export type RepositoryStorageStrategy = "date" | "flat" | "cas";

const STRATEGIES: readonly RepositoryStorageStrategy[] = ["date", "flat", "cas"];

/** Chooses the on-disk layout of a new Repository; the choice cannot be changed after creation. */
export function StorageStrategyPicker({
  value,
  onChange,
  disabled = false,
  idPrefix = "repository",
}: {
  value: RepositoryStorageStrategy;
  onChange: (strategy: RepositoryStorageStrategy) => void;
  disabled?: boolean;
  idPrefix?: string;
}) {
  const { t } = useI18n();

  return (
    <div className="flex flex-col gap-3">
      <Field label={t("manage.repositories.storageStrategy.label", "Storage layout")}>
        <RadioGroup
          name={`${idPrefix}-storage-strategy`}
          value={value}
          onValueChange={(next) => onChange(next as RepositoryStorageStrategy)}
          disabled={disabled}
          options={STRATEGIES.map((strategy) => ({
            value: strategy,
            label: strategyLabel(strategy, t),
            description: strategyDescription(strategy, t),
          }))}
        />
      </Field>
      <Alert tone="warning">
        {t(
          "manage.repositories.storageStrategy.immutableHint",
          "This choice determines the on-disk layout and cannot be changed after creation.",
        )}
      </Alert>
    </div>
  );
}

function strategyLabel(strategy: RepositoryStorageStrategy, t: ReturnType<typeof useI18n>["t"]) {
  switch (strategy) {
    case "date":
      return t("manage.repositories.storageStrategy.dateLabel", "By date");
    case "flat":
      return t("manage.repositories.storageStrategy.flatLabel", "Single folder");
    case "cas":
      return t("manage.repositories.storageStrategy.casLabel", "Content addressed");
  }
}

function strategyDescription(
  strategy: RepositoryStorageStrategy,
  t: ReturnType<typeof useI18n>["t"],
) {
  switch (strategy) {
    case "date":
      return t(
        "manage.repositories.storageStrategy.dateDescription",
        "Organizes imports as inbox/YYYY/MM/photo.jpg using the UTC import time.",
      );
    case "flat":
      return t(
        "manage.repositories.storageStrategy.flatDescription",
        "Keeps imported files together in one directory.",
      );
    case "cas":
      return t(
        "manage.repositories.storageStrategy.casDescription",
        "Uses content hashes for deterministic file paths.",
      );
  }
}
