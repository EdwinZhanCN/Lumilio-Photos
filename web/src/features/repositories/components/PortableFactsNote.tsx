import { Info } from "lucide-react";
import { useI18n } from "@/lib/i18n";

/**
 * What opening an existing Repository brings back. The folder carries each
 * file's ratings, likes and tags in its asset sidecars, restored once the
 * file's content is proven; Albums, People, Events and share links live only
 * in the catalog. Shared by every surface that opens a found Repository.
 */
export function PortableFactsNote() {
  const { t } = useI18n();
  return (
    <div role="note" className="alert alert-info alert-soft items-start gap-2 py-2 text-xs">
      <Info className="size-4 shrink-0" />
      <span className="min-w-0 flex-1">
        {t(
          "manage.repositories.portableFacts",
          "Ratings, likes and tags come back from the folder once each file is proven. Albums, People, Events and share links live only in the catalog; to get them back, restore a compatible database backup instead.",
        )}
      </span>
    </div>
  );
}
