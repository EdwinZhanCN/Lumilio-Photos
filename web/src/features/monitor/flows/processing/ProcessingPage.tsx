import { useState } from "react";
import { RefreshCw, Stethoscope } from "lucide-react";
import { Alert, Button, Skeleton } from "@lumilio/ui";
import { PageHeader, LedgerPage, Section } from "@/components/page";
import { AttentionGroup, StatusSentence, formatRelativeTime } from "@/components/ledger";
import { CollectionState, EmptyState } from "@/components/collection";
import { useI18n } from "@/lib/i18n.tsx";
import { useProcessingSummary } from "../../api/useProcessing";
import { processingFacts, processingSentence, processingTone } from "../../model/processingStatus";
import { DiagnosticsDialog } from "./DiagnosticsDialog";
import { FailedStage } from "./FailedStage";
import { PipelineTable } from "./PipelineTable";

/**
 * Processing: a status Ledger. A true sentence first, an attention group only
 * while a stage has failures, then the pipeline stage by stage.
 */
export default function ProcessingPage() {
  const { t, i18n } = useI18n();
  const [diagnosticsOpen, setDiagnosticsOpen] = useState(false);
  const query = useProcessingSummary();
  const summary = query.data;
  const stages = summary?.stages ?? [];
  const failedStages = stages.filter((stage) => (stage.failed ?? 0) > 0);

  const header = (
    <PageHeader
      title={t("monitor.processing.title", "Processing")}
      actions={
        <>
          <Button
            variant="ghost"
            leadingIcon={<RefreshCw aria-hidden />}
            pending={query.isFetching}
            onClick={() => void query.refetch()}
          >
            {t("monitor.processing.refresh", "Refresh")}
          </Button>
          <Button
            leadingIcon={<Stethoscope aria-hidden />}
            onClick={() => setDiagnosticsOpen(true)}
          >
            {t("monitor.processing.diagnostics.title", "Diagnostics")}
          </Button>
        </>
      }
    />
  );

  let status;
  if (summary) {
    const facts = processingFacts(summary);
    const checked = new Date(summary.generated_at ?? query.dataUpdatedAt);
    status = (
      <StatusSentence
        tone={processingTone(facts)}
        caption={
          Number.isNaN(checked.getTime())
            ? undefined
            : t("monitor.processing.checked", "Checked {{time}}", {
                time: formatRelativeTime(checked, i18n.language),
              })
        }
      >
        {processingSentence(t, facts)}
      </StatusSentence>
    );
  } else if (query.isError) {
    status = (
      <StatusSentence tone="attention">
        {t("monitor.processing.unreadable", "Processing could not be read.")}
      </StatusSentence>
    );
  } else {
    status = <Skeleton className="h-5 w-64" />;
  }

  const collection =
    query.isError && !summary
      ? "error"
      : !summary
        ? "loading"
        : stages.length === 0
          ? "empty"
          : "ready";

  return (
    <>
      <LedgerPage
        kind="status"
        header={header}
        status={status}
        attention={
          failedStages.length > 0 ? (
            <AttentionGroup
              label={t("monitor.processing.attention.label", "Needs attention")}
              description={t(
                "monitor.processing.attention.description",
                "Files that did not finish, and what you can do about them.",
              )}
            >
              {failedStages.map((stage) => (
                <FailedStage key={stage.id} stage={stage} />
              ))}
            </AttentionGroup>
          ) : undefined
        }
      >
        <Section
          label={t("monitor.processing.pipeline.label", "Pipeline")}
          description={t(
            "monitor.processing.pipeline.description",
            "Each step a file or Catalog update passes through, and how much work is at each.",
          )}
        >
          {query.isError && summary ? (
            <Alert tone="warning">
              {t(
                "monitor.processing.stale",
                "Refresh failed. These numbers are from the last successful read.",
              )}
            </Alert>
          ) : null}
          <CollectionState
            status={collection}
            empty={
              <EmptyState
                title={t("monitor.processing.empty.title", "No stages are reported.")}
                sentence={t(
                  "monitor.processing.empty.sentence",
                  "The Server returned no processing stages.",
                )}
              />
            }
            error={{
              message: t("monitor.processing.unreadable", "Processing could not be read."),
              onRetry: () => void query.refetch(),
            }}
          >
            <PipelineTable stages={stages} />
          </CollectionState>
        </Section>
      </LedgerPage>
      <DiagnosticsDialog open={diagnosticsOpen} onOpenChange={setDiagnosticsOpen} />
    </>
  );
}
