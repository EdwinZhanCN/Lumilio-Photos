import { Alert, Checkbox, Dialog } from "@lumilio/ui";
import type { RetryTaskOption } from "@/config/retryTasks";
import { useI18n } from "@/lib/i18n";
import type { AssetReprocessController } from "./useAssetReprocess";

type RetryTaskCategoryProps = {
  label: string;
  tasks: RetryTaskOption[];
  controller: AssetReprocessController;
};

function RetryTaskCategory({ label, tasks, controller }: RetryTaskCategoryProps) {
  const { t } = useI18n();
  if (tasks.length === 0) return null;

  return (
    <section className="flex flex-col gap-2">
      <h3 className="text-label text-fg-subtle">{label}</h3>
      <div className="flex flex-col gap-2">
        {tasks.map((task) => (
          <Checkbox
            key={task.key}
            checked={controller.selectedTasks.includes(task.key)}
            onCheckedChange={(checked) => controller.toggleTask(task.key, checked)}
            disabled={controller.isRetrying}
            label={t(`exportModal.retryTasks.${task.key}.label`, { defaultValue: task.label })}
            description={t(`exportModal.retryTasks.${task.key}.description`, {
              defaultValue: task.description,
            })}
          />
        ))}
      </div>
    </section>
  );
}

/** Choose which processing tasks to run again for one Asset. Failure stays inside the dialog. */
export function RetryProcessingDialog({ controller }: { controller: AssetReprocessController }) {
  const { t } = useI18n();
  return (
    <Dialog
      open={controller.open}
      onOpenChange={controller.setOpen}
      title={t("exportModal.retryTitle", { defaultValue: "Retry Processing Tasks" })}
      description={t("exportModal.selectedCount", {
        defaultValue: "{{count}} selected",
        count: controller.supportedSelectedCount,
      })}
      dismissible={!controller.isRetrying}
      error={controller.failure ? <Alert tone="danger">{controller.failure}</Alert> : undefined}
      primaryAction={{
        label: controller.isRetrying
          ? t("exportModal.submitting", { defaultValue: "Submitting..." })
          : t("exportModal.submitRetry", { defaultValue: "Submit Retry" }),
        onClick: () => void controller.submit(),
        pending: controller.isRetrying,
        disabled: !controller.canSubmit && !controller.isRetrying,
      }}
    >
      <div className="flex flex-col gap-4">
        <RetryTaskCategory
          label={t("exportModal.category.metadata", { defaultValue: "Metadata" })}
          tasks={controller.tasksByCategory.metadata}
          controller={controller}
        />
        <RetryTaskCategory
          label={t("exportModal.category.media", { defaultValue: "Media Processing" })}
          tasks={controller.tasksByCategory.media}
          controller={controller}
        />
        <RetryTaskCategory
          label={t("exportModal.category.ml", { defaultValue: "Machine Learning" })}
          tasks={controller.tasksByCategory.ml}
          controller={controller}
        />
        {!controller.hasRetryableTasks && (
          <p className="text-body text-fg-muted">
            {t("exportModal.noRetryTasks", {
              defaultValue: "No retry tasks are available for this asset type.",
            })}
          </p>
        )}
        <Checkbox
          checked={controller.forceFullRetry}
          onCheckedChange={controller.setForceFullRetry}
          disabled={controller.isRetrying}
          label={t("exportModal.forceFullRetry", { defaultValue: "Force full retry" })}
          description={t("exportModal.forceFullRetryHint", {
            defaultValue: "Re-run all processing tasks regardless of previous status",
          })}
        />
      </div>
    </Dialog>
  );
}
