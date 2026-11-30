import { cx, Select } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { useBrowseScope } from "./useBrowseScope";

/** A value no Repository id can take: it stands for "every Repository". */
const ALL = "all";

export default function BrowseScopeSelect({ className = "" }: { className?: string }) {
  const { t } = useI18n();
  const { repositories, browseRepositoryId, setBrowseRepositoryId, getRepositoryLabel } =
    useBrowseScope();

  if (repositories.length === 0) return null;

  return (
    <div className={cx("min-w-0", className || "w-48")}>
      <Select
        size="sm"
        value={browseRepositoryId || ALL}
        onValueChange={(next) => setBrowseRepositoryId(next === ALL ? null : next)}
        aria-label={t("assets.assetsPageHeader.scope.title", "Gallery scope")}
        options={[
          { value: ALL, label: t("navbar.repository.all", "All Repositories") },
          ...repositories.map((repo) => ({ value: repo.id, label: getRepositoryLabel(repo) })),
        ]}
      />
    </div>
  );
}
