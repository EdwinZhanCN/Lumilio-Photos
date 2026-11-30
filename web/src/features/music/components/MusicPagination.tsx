import { Button } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";

type MusicPaginationProps = {
  offset: number;
  pageSize: number;
  total: number;
  isFetching?: boolean;
  onPrevious: () => void;
  onNext: () => void;
};

/** Previous and Next for a list that pages by offset, with the range it shows. */
export default function MusicPagination({
  offset,
  pageSize,
  total,
  isFetching,
  onPrevious,
  onNext,
}: MusicPaginationProps) {
  const { t } = useI18n();
  const start = Math.min(offset + 1, total);
  const end = Math.min(offset + pageSize, total);
  return (
    <nav
      aria-label={t("music.pagination.label", "Music pages")}
      className="flex items-center justify-between gap-3 py-4"
    >
      <Button size="sm" disabled={offset === 0 || isFetching} onClick={onPrevious}>
        {t("common.previous", "Previous")}
      </Button>
      <span className="text-caption text-fg-muted tabular-nums">
        {t("music.pagination.range", "{{start}} to {{end}} of {{total}}", { start, end, total })}
      </span>
      <Button size="sm" disabled={end >= total || isFetching} onClick={onNext}>
        {t("common.next", "Next")}
      </Button>
    </nav>
  );
}
