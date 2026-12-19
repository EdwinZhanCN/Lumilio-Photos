// web/'s PersonMergeDialog: check the people who are really this person
// (PersonPicker), review, then confirm the merge.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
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
  const merging = signal(false);
  // web/'s merge: the confirmation waits on the request; a refusal closes it
  // and is said inside the merge dialog, above its buttons.
  async function merge() {
    failure.set("");
    merging.set(true);
    try {
      await mergePeople(props.personId, selected());
      toast(t("people.merge.success"), { tone: "success" });
      props.onMerged();
      props.onClose();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("people.merge.error")));
    } finally {
      merging.set(false);
    }
  }
  return (
    <>
      <Dialog
        open
        title={t("people.merge.title")}
        description={t("people.merge.description", { name: props.name })}
        onClose={props.onClose}
        dismissible={!merging()}
        error={failure() || undefined}
        footer={
          <>
            <Button label={t("common.cancel")} disabled={merging()} onPress={props.onClose} />
            <Button variant="primary" label={t("people.merge.review")} disabled={selected().length === 0} onPress={() => confirming.set(true)} />
          </>
        }
      >
        <PersonPicker excludeId={props.personId} multi selected={selected()} onChange={(ids) => selected.set(ids)} />
      </Dialog>
      <ConfirmDialog
        open={confirming()}
        destructive
        title={tn("people.merge.confirmTitle", selected().length, { name: props.name })}
        description={t("people.merge.confirmDescription")}
        confirmLabel={t("people.merge.confirm")}
        cancelLabel={t("common.cancel")}
        onConfirm={merge}
        onClose={() => confirming.set(false)}
      />
    </>
  );
}
