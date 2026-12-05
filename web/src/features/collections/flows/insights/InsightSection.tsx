import { Count, ProgressBar, Skeleton } from "@lumilio/ui";
import { Section } from "@/components/page";
import { Group, Row, type GroupColumn } from "@/components/ledger";
import { CollectionState } from "@/components/collection";
import { useI18n } from "@/lib/i18n.tsx";
import { localizeProblem } from "@/lib/http-commons/problem";

export interface InsightRow {
  key: string;
  name: string;
  /** What qualifies the name, on a second line (the lens of a body). */
  qualifier?: string;
  value: number;
}

export interface InsightSectionProps {
  label: string;
  description: string;
  /** Head of the name column. */
  nameLabel: string;
  rows: InsightRow[];
  pending: boolean;
  error: unknown;
  onRetry: () => void;
  /** The sentence shown when the Server has nothing to count. */
  emptySentence: string;
}

/**
 * One Insights section: a Ledger group of rows, each with one straight neutral
 * bar scaled to the largest value of the group and its count.
 */
export function InsightSection({
  label,
  description,
  nameLabel,
  rows,
  pending,
  error,
  onRetry,
  emptySentence,
}: InsightSectionProps) {
  const { t } = useI18n();
  const max = rows.reduce((largest, row) => Math.max(largest, row.value), 0);
  const columns = [
    { label: t("collections.insights.barColumn", "Relative"), width: 200 },
    { label: t("collections.insights.countColumn", "Assets"), align: "right", width: 96 },
  ] satisfies GroupColumn[];
  const status = pending ? "loading" : error ? "error" : rows.length === 0 ? "empty" : "ready";

  return (
    <Section label={label} description={description}>
      <CollectionState
        status={status}
        loading={
          <div className="flex flex-col gap-2">
            <Skeleton className="h-11 w-full" />
            <Skeleton className="h-11 w-full" />
            <Skeleton className="h-11 w-full" />
          </div>
        }
        empty={<p className="py-2 text-body text-fg-muted">{emptySentence}</p>}
        error={{
          message: localizeProblem(
            error,
            t,
            t("collections.insights.loadError", "These figures could not be loaded."),
          ),
          onRetry,
        }}
      >
        <Group aria-label={label} nameLabel={nameLabel} columns={columns}>
          {rows.map((row) => (
            <Row
              key={row.key}
              name={row.name}
              description={row.qualifier}
              cells={[
                <ProgressBar
                  key="bar"
                  tone="neutral"
                  className="w-full self-center"
                  value={row.value}
                  max={max}
                  aria-label={row.name}
                />,
                <Count key="count" value={row.value} zeroMuted />,
              ]}
            />
          ))}
        </Group>
      </CollectionState>
    </Section>
  );
}
