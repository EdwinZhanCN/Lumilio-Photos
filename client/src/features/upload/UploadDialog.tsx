// The Upload dialog (web/'s UploadDialog): the deliberate path. Choose the
// Repository (the Primary by default), choose or drop files or a folder, then
// Upload. Files with an unsupported format are left out and counted; a
// Repository that cannot take uploads (the Server unreachable, low on space,
// unavailable) says why and Upload waits. The supported formats fold away
// under the zone (web/'s SupportedFormats). A closed dialog keeps nothing.
import { cleanup, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, LabelText } from "lumilio-ui";
import { Disclosure, Select } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { formatBytes } from "../../lib/format";
import { reachability } from "../../lib/health";
import { tn } from "../../lib/i18n";
import { toast } from "../../lib/toast";
import { pickFiles, releaseFiles, type PickedFile } from "../../platform/files";
import { loadRepositoryOptions, repositoryDisplayName, type RepositoryOption } from "../repositories";
import { getAcceptString, getFormatGroups } from "./model/accept-file-extensions";
import { blockedSentence } from "./copy";
import { blockedReasonFor, type BlockedReason as Blocked } from "./model/blocked";
import { partitionFiles } from "./model/intake";
import { dialogOpen, dropTarget, lastRepositoryId, readable, stageDropsInDialog, startUpload } from "./state";

/** web/'s SupportedFormats: the formats the Server accepts, grouped by kind, folded away until asked for. */
function SupportedFormats() {
  const labels: Record<string, () => string> = {
    Photos: () => t("upload.formats.photos"),
    "RAW Formats": () => t("upload.formats.raw"),
    Videos: () => t("upload.formats.videos"),
    Audio: () => t("upload.formats.audio"),
  };
  return (
    <Disclosure title={t("upload.formats.title")}>
      <View class="gap-3 pt-1">
        {getFormatGroups().map((group) => (
          <View role="group" accessibilityLabel={labels[group.category]?.() ?? group.category} class="gap-1">
            <LabelText role="header" accessibilityLevel={3}>
              {labels[group.category]?.() ?? group.category}
            </LabelText>
            <Text class="font-mono text-xs text-fg-muted">{group.formats.map((format) => format.ext).join(" ")}</Text>
          </View>
        ))}
      </View>
    </Disclosure>
  );
}

export function UploadDialog() {
  const files = signal<PickedFile[]>([]);
  const leftOut = signal(0);
  const repositories = signal<RepositoryOption[] | null>(null);
  const repositoriesFailed = signal(false);
  const chosen = signal<string | null>(null);
  void loadRepositoryOptions().then(
    (list) => repositories.set(list),
    () => {
      repositoriesFailed.set(true);
      repositories.set([]);
    },
  );
  const target = () => (repositories() ?? []).find((repository) => repository.id === (chosen() ?? lastRepositoryId())) ?? (repositories() ?? []).find((repository) => repository.role === "primary");
  // The Server unreachable reads as web/'s offline: neither can take a file.
  const blocked = (): Blocked | undefined => (repositoriesFailed() ? "unavailable" : blockedReasonFor({ online: reachability() !== "unreachable", target: target() }));

  function stage(incoming: PickedFile[]) {
    if (incoming.length === 0) return;
    const { accepted, rejected } = partitionFiles(incoming);
    leftOut.set(leftOut() + rejected.length);
    void releaseFiles(rejected);
    if (accepted.length === 0) toast(t("upload.dialog.noneSupported"), { tone: "danger" });
    else files.set([...files(), ...accepted]);
  }
  // Files dropped while the dialog is open are staged here (web/'s drop zone).
  cleanup(stageDropsInDialog(stage));
  async function choose(kind: "files" | "folder") {
    stage(await readable(kind === "files" ? pickFiles("files", getAcceptString(), t("upload.formats.title")) : pickFiles("folder")));
  }
  function clear() {
    void releaseFiles(files());
    files.set([]);
    leftOut.set(0);
  }
  function close() {
    clear();
    dialogOpen.set(false);
  }
  const total = () => files().reduce((sum, file) => sum + file.size, 0);

  return (
    <Dialog
      open={dialogOpen()}
      title={t("upload.dialog.title")}
      description={t("upload.dialog.description")}
      onClose={close}
      footer={
        <>
          <Button label={t("common.cancel")} onPress={close} />
          <Button
            variant="primary"
            label={t("upload.dialog.action")}
            disabled={files().length === 0 || blocked() !== undefined}
            onPress={() => {
              startUpload(files(), { repositoryId: target()?.id, repositoryName: target() ? repositoryDisplayName(target()!) : undefined });
              files.set([]);
              leftOut.set(0);
              dialogOpen.set(false);
            }}
          />
        </>
      }
    >
      <View class="gap-4" {...dropTarget}>
        <Select
          label={t("upload.dialog.repository")}
          value={target()?.id ?? null}
          disabled={repositories() === null || repositoriesFailed()}
          options={(repositories() ?? []).map((repository) => ({ value: repository.id, title: repositoryDisplayName(repository) }))}
          onChange={(value) => chosen.set(value)}
        />
        <If when={repositories() !== null && blocked()}>
          <Alert tone="warning">{repositoriesFailed() ? t("navbar.repository.unavailable") : blockedSentence[blocked()!]()}</Alert>
        </If>
        <View class="gap-3 rounded-lg border border-border-strong bg-bg-sunken p-4">
          <Text class="text-sm text-fg">{files().length > 0 ? tn("upload.dialog.staged", files().length, { size: formatBytes(total(), 1) }) : t("upload.dialog.drop")}</Text>
          <If when={leftOut() > 0}>
            <Text class="text-xs text-fg-muted">{tn("upload.dialog.leftOut", leftOut())}</Text>
          </If>
          <View class="flex-row flex-wrap gap-2">
            <Button size="sm" label={t("upload.dialog.chooseFiles")} onPress={() => void choose("files")} />
            <Button size="sm" label={t("upload.dialog.chooseFolder")} onPress={() => void choose("folder")} />
            <If when={files().length > 0}>
              <Button size="sm" variant="ghost" label={t("upload.dialog.clear")} onPress={clear} />
            </If>
          </View>
        </View>
        <SupportedFormats />
      </View>
    </Dialog>
  );
}
