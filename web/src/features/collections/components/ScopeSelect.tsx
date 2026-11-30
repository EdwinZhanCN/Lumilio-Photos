import { Select } from "@lumilio/ui";
import { useBrowseScope } from "@/features/repositories";
import { useI18n } from "@/lib/i18n.tsx";

const ALL = "all";

/**
 * The Repository scope as one quiet control. With a single Repository there is
 * nothing to choose, so it draws nothing.
 */
export function ScopeSelect() {
  const { t } = useI18n();
  const { repositories, browseRepositoryId, setBrowseRepositoryId, getRepositoryLabel } =
    useBrowseScope();

  if (repositories.length < 2) return null;

  return (
    <Select
      size="sm"
      aria-label={t("collections.scope.label", "Repository scope")}
      value={browseRepositoryId || ALL}
      onValueChange={(next) => setBrowseRepositoryId(next === ALL ? null : next)}
      options={[
        { value: ALL, label: t("navbar.repository.all", "All Repositories") },
        ...repositories.map((repository) => ({
          value: repository.id,
          label: getRepositoryLabel(repository),
        })),
      ]}
    />
  );
}
