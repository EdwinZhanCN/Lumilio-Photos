// The Upload dialog (web/'s UploadDialog): choose the Repository, choose files
// or a folder, then Upload. Files with an unsupported format are left out and
// counted. The Repository defaults to the Primary Repository.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { Select } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { formatBytes } from "../../lib/format";
import { tn } from "../../lib/i18n";
import { toast } from "../../lib/toast";
import { pickFiles, releaseFiles, type PickedFile } from "../../platform/files";
import { loadRepositoryOptions, repositoryDisplayName, type RepositoryOption } from "../repositories";
import { getAcceptString } from "./model/accept-file-extensions";
import { partitionFiles } from "./model/intake";
import { dialogOpen, lastRepositoryId, startUpload } from "./state";

export function UploadDialog() {
  const files = signal<PickedFile[]>([]);
  const leftOut = signal(0);
  const repositories = signal<RepositoryOption[]>([]);
  const chosen = signal<string | null>(null);
  void loadRepositoryOptions().then((list) => repositories.set(list), () => repositories.set([]));
  const target = () =>
    repositories().find((repository) => repository.id === (chosen() ?? lastRepositoryId())) ?? repositories().find((repository) => repository.role === "primary");

  async function choose(kind: "files" | "folder") {
    const picked = await pickFiles(kind, kind === "files" ? getAcceptString() : "");
    if (picked.length === 0) return;
    const { accepted, rejected } = partitionFiles(picked);
    leftOut.set(leftOut() + rejected.length);
    void releaseFiles(rejected);
    if (accepted.length === 0) toast(t("upload.dialog.noneSupported"), { tone: "danger" });
    else files.set([...files(), ...accepted]);
  }
  function close() {
    void releaseFiles(files());
    files.set([]);
    leftOut.set(0);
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
        <Button
          variant="primary"
          label={t("upload.dialog.action")}
          disabled={files().length === 0 || !target()}
          onPress={() => {
            startUpload(files(), target()?.id);
            files.set([]);
            leftOut.set(0);
            dialogOpen.set(false);
          }}
        />
      }
    >
      <View class="gap-4">
        <Select
          label={t("upload.dialog.repository")}
          value={target()?.id ?? null}
          options={repositories().map((repository) => ({ value: repository.id, title: repositoryDisplayName(repository) }))}
          onChange={(value) => chosen.set(value)}
        />
        <View class="gap-3 rounded-lg border border-border-strong bg-bg-sunken p-4">
          <Text class="text-sm text-fg">
            {files().length > 0 ? tn("upload.dialog.staged", files().length, { size: formatBytes(total(), 1) }) : t("upload.dialog.drop")}
          </Text>
          {leftOut() > 0 ? <Text class="text-xs text-fg-muted">{tn("upload.dialog.leftOut", leftOut())}</Text> : null}
          <View class="flex-row flex-wrap gap-2">
            <Button size="sm" label={t("upload.dialog.chooseFiles")} onPress={() => void choose("files")} />
            <Button size="sm" label={t("upload.dialog.chooseFolder")} onPress={() => void choose("folder")} />
            {files().length > 0 ? (
              <Button
                size="sm"
                variant="ghost"
                label={t("upload.dialog.clear")}
                onPress={() => {
                  void releaseFiles(files());
                  files.set([]);
                  leftOut.set(0);
                }}
              />
            ) : null}
          </View>
        </View>
      </View>
    </Dialog>
  );
}
