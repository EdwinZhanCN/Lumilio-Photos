import { Link } from "react-router-dom";
import { Button } from "@lumilio/ui";
import { EmptyState } from "@/components/collection";
import { useI18n } from "@/lib/i18n.tsx";

/** An unknown address: one sentence and one way back. */
export default function NotFound(): React.ReactNode {
  const { t } = useI18n();

  return (
    <main className="mx-auto w-full max-w-3xl px-6 py-16 text-fg">
      <EmptyState
        title={t("notFound.title", "This page does not exist")}
        sentence={t("notFound.description", "The address may be outdated or mistyped.")}
        action={
          <Button variant="outline" render={<Link to="/" />}>
            {t("notFound.home", "Go to Assets")}
          </Button>
        }
      />
    </main>
  );
}
