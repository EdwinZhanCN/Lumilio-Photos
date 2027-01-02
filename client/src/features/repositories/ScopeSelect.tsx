import { resource, View } from "nsh";
import { t } from "nsh/i18n";
import { Select } from "lumilio-ui/controls";
import { onLibraryChange } from "../../lib/libraryVersion";
import { browseRepositoryId, setBrowseRepositoryId } from "../../lib/preferences";
import { loadRepositoryOptions, repositoryDisplayName } from "./options";

/** Shared by collection headers. A single Repository needs no selector. */
export function ScopeSelect() {
  const repositories = resource(() => loadRepositoryOptions());
  onLibraryChange(() => void repositories.refetch());
  return (
    <If when={(repositories()?.length ?? 0) > 1}>
      <View class="w-40 max-w-full">
        <Select
          size="sm"
          label={t("collections.scope.label")}
          value={browseRepositoryId() ?? "all"}
          options={[{ value: "all", title: t("navbar.repository.all") }, ...(repositories() ?? []).map((r) => ({ value: r.id, title: repositoryDisplayName(r) }))]}
          onChange={(value) => void setBrowseRepositoryId(value === "all" ? null : value)}
        />
      </View>
    </If>
  );
}
