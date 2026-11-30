import { RefreshCw } from "lucide-react";
import { Alert, Button, Field, Input } from "@lumilio/ui";
import { DefinitionList } from "@/components/ledger";
import { StorageRiskConfirmation, StorageStrategyPicker } from "@/features/repositories";
import { useI18n } from "@/lib/i18n.tsx";
import { formatBytes } from "@/lib/utils/formatters";
import type { TFunction } from "i18next";
import { repositoryNameErrorMessage } from "../../model/repositoryNameValidation.ts";
import type { SetupDefaultStorage, SetupPrimaryReview } from "../../api/useSetupPrimaryTarget.ts";
import { usePrimarySetup, type PrimarySetupOutcome } from "./usePrimarySetup.ts";

type Props = {
  /** `bootstrap` inside the first-run setup, `gate` for a later sign-in. */
  variant: "bootstrap" | "gate";
  onCompleted: (outcome: PrimarySetupOutcome) => void | Promise<void>;
};

/**
 * Renders the Server's review of the Primary Repository target and the one
 * decision it allows: create, adopt what is already there, or start fresh
 * elsewhere through the host. The copy never guesses past the review state.
 */
export default function PrimarySetupPanel({ variant, onCompleted }: Props) {
  const { t } = useI18n();
  const setup = usePrimarySetup({ onCompleted });
  // First-run screens carry 40 px controls; the later gate is an ordinary surface.
  const size = variant === "bootstrap" ? "lg" : "md";

  if (setup.targetQuery.isPending) {
    return (
      <p className="py-6 text-body text-fg-muted">
        {t("auth.primaryRepository.loading", {
          defaultValue: "Checking Primary Repository setup...",
        })}
      </p>
    );
  }
  if (setup.targetQuery.isError || !setup.target) {
    return (
      <div className="flex flex-col items-start gap-3">
        <Alert tone="danger" className="w-full">
          {t("auth.primarySetup.loadFailed", "Unable to load the Primary Repository setup review.")}
        </Alert>
        <CheckAgain size={size} onClick={() => void setup.targetQuery.refetch()} />
      </div>
    );
  }

  const defaultStorage = setup.defaultStorage;
  const review = setup.review;
  const freshElsewhere = <FreshElsewhere nativeHost={setup.nativeHost} />;

  if (defaultStorage && defaultStorage.state !== "ready") {
    return (
      <div className="flex flex-col items-start gap-4">
        <Alert
          tone="warning"
          className="w-full"
          title={t(
            "auth.primarySetup.defaultStorage.title",
            "The Default Storage Location needs attention",
          )}
        >
          <p>{defaultStorageCopy(defaultStorage, t)}</p>
          {defaultStorage.path ? (
            <code className="mt-1 block truncate font-mono text-mono">{defaultStorage.path}</code>
          ) : null}
        </Alert>
        {freshElsewhere}
        <CheckAgain size={size} onClick={() => void setup.refreshReview()} />
      </div>
    );
  }
  if (!review) {
    return (
      <div className="flex flex-col items-start gap-4">
        <Alert
          tone="warning"
          className="w-full"
          title={t("auth.primaryRepository.targetUnavailable", {
            defaultValue:
              "The Default Storage Location cannot hold the Primary Repository right now.",
          })}
        >
          {setup.reviewProblem ? <p>{setup.reviewProblem}</p> : null}
        </Alert>
        {freshElsewhere}
        <CheckAgain size={size} onClick={() => void setup.refreshReview()} />
      </div>
    );
  }

  const existing = review.existing;
  const recovery = review.recovery;
  const layoutMissing = review.layout_missing ?? [];

  if (setup.canAdopt && existing) {
    const facts = recovery
      ? [
          {
            label: t("auth.primarySetup.adopt.heldTrash", "Held in Trash"),
            value: t("auth.primarySetup.adopt.heldTrashValue", "{{count}} files ({{size}})", {
              count: recovery.trash_files ?? 0,
              size: formatBytes(recovery.trash_bytes ?? 0),
            }),
          },
          {
            label: t("auth.primarySetup.adopt.studio", "Studio edits"),
            value: String(recovery.studio_records ?? 0),
          },
          {
            label: t("auth.primarySetup.adopt.assetSidecars", "Ratings, likes and tags"),
            value: String(recovery.asset_sidecar_files ?? 0),
          },
          {
            label: t("auth.primarySetup.adopt.staging", "Unfinished uploads"),
            value: String(recovery.staging_files ?? 0),
          },
          {
            label: t("auth.primarySetup.adopt.unknown", "Other private files"),
            value: String(recovery.unknown_files ?? 0),
          },
        ]
      : [];
    return (
      <div className="flex flex-col gap-4">
        {setup.error ? <Alert tone="danger">{setup.error}</Alert> : null}
        <Alert
          tone="neutral"
          title={t("auth.primarySetup.adopt.title", "A Primary Repository is already here")}
        >
          <p>
            {t(
              "auth.primarySetup.adopt.body",
              "{{name}} was found in the primary/ folder of the Default Storage Location. Adopt it to keep its identity and every file, or start fresh elsewhere. Nothing changes until you choose.",
              {
                name:
                  existing.name ||
                  t("auth.primarySetup.adopt.unnamed", "An earlier Primary Repository"),
              },
            )}
          </p>
        </Alert>
        <DefinitionList
          labelWidth={176}
          items={[
            {
              label: t("auth.primarySetup.adopt.identity", "Identity"),
              value: <span className="font-mono text-mono">{existing.repository_id}</span>,
            },
            ...facts,
          ]}
        />
        {layoutMissing.length > 0 ? (
          <p className="text-caption text-fg-muted">
            {t(
              "auth.primarySetup.adopt.layoutRepair",
              "Its {{folders}} folder is missing and will be added empty; nothing else in the folder changes.",
              { folders: layoutMissing.join(", ") },
            )}
          </p>
        ) : null}
        <p className="text-body text-fg-muted">
          {t(
            "auth.primarySetup.adopt.disclosure",
            "Ratings, likes and tags come back from the folder, counted above, once their photos are proven. Albums, People, Events and share links live only in the catalog; to get them back, restore a compatible database backup of the earlier installation instead of adopting. Adoption rebuilds only what the folder carries: trashed files stay held until you decide, and Studio edits reattach once their photos are proven.",
          )}
        </p>
        <StorageRiskConfirmation
          risks={setup.placementRisks}
          checked={setup.riskAcknowledged}
          onChange={setup.setRiskAcknowledged}
          disabled={setup.isPending}
        />
        <Button
          type="button"
          variant="ink"
          size={size}
          fullWidth
          pending={setup.isPending}
          disabled={!setup.canSubmitAdopt}
          onClick={() => void setup.submitAdopt()}
        >
          {t("auth.primarySetup.adopt.submit", "Adopt Primary Repository")}
        </Button>
        {freshElsewhere}
      </div>
    );
  }

  if (!setup.canCreate) {
    return (
      <div className="flex flex-col items-start gap-4">
        <Alert
          tone="warning"
          className="w-full"
          title={t(
            "auth.primarySetup.blocked.title",
            "The primary/ folder cannot become the Primary Repository",
          )}
        >
          <p>{blockedReviewCopy(review, t)}</p>
          {setup.reviewProblem && review.state === "unavailable" ? (
            <p>{setup.reviewProblem}</p>
          ) : null}
        </Alert>
        {freshElsewhere}
        <CheckAgain size={size} onClick={() => void setup.refreshReview()} />
      </div>
    );
  }

  return (
    <form className="flex flex-col gap-4" onSubmit={(event) => void setup.submitCreate(event)}>
      {setup.error ? <Alert tone="danger">{setup.error}</Alert> : null}
      <Field
        label={t("auth.primaryRepository.name", { defaultValue: "Name" })}
        hint={t(
          "auth.primaryRepository.nameHint",
          "This display name can be changed later. The Primary Repository directory remains primary/.",
        )}
        error={
          setup.name.length > 0 && setup.nameError
            ? repositoryNameErrorMessage(setup.nameError, t)
            : undefined
        }
        required
      >
        <Input
          size={size}
          type="text"
          value={setup.name}
          onChange={(event) => setup.setName(event.target.value)}
          disabled={setup.isPending}
        />
      </Field>
      <div className="flex flex-col gap-1">
        <DefinitionList
          labelWidth={176}
          items={[
            {
              label: t("auth.primaryRepository.storageLocation", {
                defaultValue: "Default Storage Location",
              }),
              value: <span className="font-mono text-mono">{setup.storageLocationPath}</span>,
            },
          ]}
        />
        <p className="text-caption text-fg-muted">
          {t("auth.primaryRepository.storageLocationHint", {
            defaultValue:
              "Set by server configuration. Lumilio creates the Primary Repository in this Default Storage Location's primary/ folder.",
          })}
        </p>
      </div>
      <StorageStrategyPicker
        value={setup.storageStrategy}
        onChange={setup.setStorageStrategy}
        disabled={setup.isPending}
        idPrefix={variant === "bootstrap" ? "bootstrap-primary" : "primary-gate"}
      />
      {setup.reviewProblem ? <Alert tone="warning">{setup.reviewProblem}</Alert> : null}
      <StorageRiskConfirmation
        risks={setup.placementRisks}
        checked={setup.riskAcknowledged}
        onChange={setup.setRiskAcknowledged}
        disabled={setup.isPending}
      />
      <Button
        type="submit"
        variant="ink"
        size={size}
        fullWidth
        pending={setup.isPending}
        disabled={!setup.canSubmitCreate}
      >
        {variant === "bootstrap"
          ? t("auth.bootstrap.repository.submit", { defaultValue: "Create Primary Repository" })
          : t("auth.primaryRepository.submit", { defaultValue: "Create Primary Repository" })}
      </Button>
    </form>
  );
}

function CheckAgain({ onClick, size }: { onClick: () => void; size: "md" | "lg" }) {
  const { t } = useI18n();
  return (
    <Button variant="outline" size={size} leadingIcon={<RefreshCw />} onClick={onClick}>
      {t("auth.storageRecovery.checkAgain", "Check Again")}
    </Button>
  );
}

/**
 * The only way out when the fixed target cannot be used: the host changes the
 * Default Storage Location, the current folder is left untouched, and setup
 * creates the Primary Repository in the new one.
 */
function FreshElsewhere({ nativeHost }: { nativeHost: boolean }) {
  const { t } = useI18n();
  return (
    <section className="flex flex-col gap-1">
      <h2 className="text-body font-medium text-fg">
        {t("auth.primarySetup.freshElsewhere.title", "Start fresh elsewhere")}
      </h2>
      <p className="text-body text-fg-muted">
        {nativeHost
          ? t(
              "auth.primarySetup.freshElsewhere.desktop",
              "Open Settings → Storage in Lumilio Photos Desktop, choose another folder and apply it. The current folder is left untouched, and a new Primary Repository is created in the new one.",
            )
          : t(
              "auth.primarySetup.freshElsewhere.server",
              "Point storage.path in server.toml (Docker: the media volume) at another folder and restart the server. The current folder is left untouched, and a new Primary Repository is created in the new one.",
            )}
      </p>
    </section>
  );
}

function defaultStorageCopy(storage: SetupDefaultStorage, t: TFunction): string {
  switch (storage.state) {
    case "offline":
      return t(
        "auth.primarySetup.defaultStorage.offline",
        "The configured folder is not reachable right now. Reconnect the disk or mount, then check again.",
      );
    case "path_changed":
      return t(
        "auth.primarySetup.defaultStorage.pathChanged",
        "The configured path differs from the registered Default Storage Location and was not accepted as a move.",
      );
    case "marker_missing":
      return t(
        "auth.primarySetup.defaultStorage.markerMissing",
        "The folder lost its .lumilioroot marker. Restore it from a known backup; Lumilio never writes a new one over a registered folder.",
      );
    case "marker_invalid":
      return t(
        "auth.primarySetup.defaultStorage.markerInvalid",
        "The folder's .lumilioroot marker cannot be read. It is left untouched; restore it from a known backup or start fresh elsewhere.",
      );
    case "marker_unsupported":
      return t(
        "auth.primarySetup.defaultStorage.markerUnsupported",
        "The folder's .lumilioroot marker was written by a newer Lumilio Photos. Install that version, or start fresh elsewhere.",
      );
    case "identity_mismatch":
      return t(
        "auth.primarySetup.defaultStorage.identityMismatch",
        "The folder carries a different Storage Location identity than the one registered here.",
      );
    case "repository_marker":
      return t(
        "auth.primarySetup.defaultStorage.repositoryMarker",
        "The configured folder is itself a Repository. Point the Default Storage Location at its parent or at another folder.",
      );
    case "unregistered":
      return t(
        "auth.primarySetup.defaultStorage.unregistered",
        "The folder could not be registered when the server started. Check the server log, fix the folder, then restart.",
      );
    default:
      return t(
        "auth.primarySetup.defaultStorage.unavailable",
        "The folder cannot be inspected right now. Check its access and mount, then check again.",
      );
  }
}

function blockedReviewCopy(review: SetupPrimaryReview, t: TFunction): string {
  switch (review.state) {
    case "registered":
      return t(
        "auth.primarySetup.blocked.registered",
        "The Repository in primary/ is already registered in this catalog, so it cannot become the Primary Repository.",
      );
    case "nonempty_unmarked":
      return t(
        "auth.primarySetup.blocked.nonemptyUnmarked",
        "primary/ holds files but no Repository marker. Lumilio never initializes over them. Move them out of primary/ to create a new Primary Repository here, or start fresh elsewhere.",
      );
    case "marker_invalid":
      return t(
        "auth.primarySetup.blocked.markerInvalid",
        "The Repository marker in primary/ cannot be read. It is left untouched. Restore .lumiliorepo from a known backup, or start fresh elsewhere.",
      );
    case "marker_unsupported":
      return t(
        "auth.primarySetup.blocked.markerUnsupported",
        "The Repository in primary/ was written by a newer Lumilio Photos. Install that version, or start fresh elsewhere.",
      );
    default:
      return t(
        "auth.primarySetup.blocked.unavailable",
        "primary/ cannot be inspected right now. Check its access and mount, then check again.",
      );
  }
}
