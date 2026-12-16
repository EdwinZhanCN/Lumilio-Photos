// web/'s PersonMergeDialog: check the people who are really this person
// (PersonPicker), review, then confirm the merge.
import { signal, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button } from "lumilio-ui";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { mergePeople } from "./api";
import { PersonPicker } from "./PersonPicker";

export function MergeDialog(props: { personId: number; name: string; onClose: () => void; onMerged: () => void }) {
  const selected = signal<number[]>([]);
  const confirming = signal(false);
  const failure = signal("");
  async function merge() {
    try {
      await mergePeople(props.personId, selected());
      toast(t("people.merge.success"), { tone: "success" });
      props.onMerged();
      props.onClose();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("people.merge.error")));
    }
  }
  return (
    <>
      <Dialog
        open
        title={t("people.merge.title")}
        description={t("people.merge.description", { name: props.name })}
        onClose={props.onClose}
        footer={
          <View class="flex-row gap-2">
            <Button variant="ghost" label={t("common.cancel")} onPress={props.onClose} />
            <Button variant="primary" label={t("people.merge.review")} disabled={selected().length === 0} onPress={() => confirming.set(true)} />
          </View>
        }
      >
        <View class="gap-3">
          {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
          <PersonPicker excludeId={props.personId} multi selected={selected()} onChange={(ids) => selected.set(ids)} />
        </View>
      </Dialog>
      <ConfirmDialog
        open={confirming()}
        destructive
        title={tn("people.merge.confirmTitle", selected().length, { name: props.name })}
        description={t("people.merge.confirmDescription")}
        confirmLabel={t("people.merge.confirm")}
        cancelLabel={t("common.cancel")}
        onConfirm={() => void merge()}
        onClose={() => confirming.set(false)}
      />
    </>
  );
}
