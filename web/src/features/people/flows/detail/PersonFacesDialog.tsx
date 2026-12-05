import { useEffect, useMemo, useState } from "react";
import { Star, UserRoundCog, UserRoundX } from "lucide-react";
import { Alert, Button, ConfirmDialog, Dialog, Skeleton, cx } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { useMessage } from "@/features/notifications";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { assetUrls } from "@/lib/assets/assetUrls";
import {
  useMoveFace,
  usePersonFaces,
  useRemoveFaceFromPerson,
  useSetPersonCover,
} from "../../api/usePeople";
import PersonPicker from "./PersonPicker";

interface PersonFacesDialogProps {
  open: boolean;
  personId: number;
  onClose: () => void;
}

type Step = "move" | "remove" | null;

/**
 * Face review for one person: every detected face as a crop, chosen by
 * pressing it. Choosing one face offers "Set as cover"; choosing any offers
 * moving them to another person or removing them from this one. Corrections
 * belong to the person, so every face is shown whatever Repository it is in.
 */
export default function PersonFacesDialog({ open, personId, onClose }: PersonFacesDialogProps) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const { faces, total, isLoading, isError } = usePersonFaces(open ? personId : undefined);
  const { setPersonCover, isSettingCover } = useSetPersonCover();
  const { moveFace, isMoving } = useMoveFace();
  const { removeFace, isRemoving } = useRemoveFaceFromPerson();
  const [selected, setSelected] = useState<number[]>([]);
  const [step, setStep] = useState<Step>(null);
  const [targetIds, setTargetIds] = useState<number[]>([]);
  const [failure, setFailure] = useState<string | null>(null);
  const busy = isSettingCover || isMoving || isRemoving;

  useEffect(() => {
    if (open) return;
    setSelected([]);
    setStep(null);
    setTargetIds([]);
    setFailure(null);
  }, [open]);

  const chosen = useMemo(() => new Set(selected), [selected]);
  const toggle = (faceId: number) =>
    setSelected((current) =>
      current.includes(faceId) ? current.filter((id) => id !== faceId) : [...current, faceId],
    );

  const run = async (action: () => Promise<unknown>, success: string, fallback: string) => {
    setFailure(null);
    try {
      await action();
      showMessage("success", success);
      return true;
    } catch (error) {
      setFailure(localizeAPIProblem(error, t, fallback));
      return false;
    }
  };

  const setCover = () =>
    run(
      () => setPersonCover(personId, selected[0]),
      t("people.cover.success", "Cover updated"),
      t("people.cover.error", "The cover could not be set."),
    );

  const move = async () => {
    const targetId = targetIds[0];
    if (!targetId) return;
    const done = await run(
      () => Promise.all(selected.map((faceId) => moveFace(personId, faceId, targetId))),
      t("people.moveFace.bulkSuccess", "Moved {{count}} faces", { count: selected.length }),
      t("people.moveFace.bulkError", "The faces could not be moved."),
    );
    if (done) {
      setSelected([]);
      setStep(null);
      setTargetIds([]);
    }
  };

  const remove = async () => {
    const done = await run(
      () => Promise.all(selected.map((faceId) => removeFace(personId, faceId))),
      t("people.removeFace.bulkSuccess", "Removed {{count}} faces", { count: selected.length }),
      t("people.removeFace.bulkError", "The faces could not be removed."),
    );
    setStep(null);
    if (done) setSelected([]);
  };

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(next) => !next && onClose()}
        size="lg"
        title={t("people.faces.title", "Faces")}
        description={
          isLoading ? undefined : t("people.faces.count", "{{count}} faces", { count: total })
        }
        dismissible={!busy}
        error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
        cancelLabel={t("common.close", "Close")}
      >
        <div className="flex flex-col gap-4">
          <div className="flex min-h-8 flex-wrap items-center gap-2">
            <span className="mr-auto text-fg-muted" aria-live="polite">
              {t("people.faces.selectedCount", "{{count}} selected", { count: selected.length })}
            </span>
            <Button
              size="sm"
              variant="ghost"
              leadingIcon={<Star />}
              disabled={selected.length !== 1 || busy}
              pending={isSettingCover}
              onClick={() => void setCover()}
            >
              {t("people.faces.setCover", "Set as cover")}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              leadingIcon={<UserRoundCog />}
              disabled={selected.length === 0 || busy}
              onClick={() => {
                setTargetIds([]);
                setStep("move");
              }}
            >
              {t("people.faces.move", "Move to another person")}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              leadingIcon={<UserRoundX />}
              disabled={selected.length === 0 || busy}
              onClick={() => setStep("remove")}
            >
              {t("people.faces.remove", "Remove from this person")}
            </Button>
          </div>

          {isLoading ? (
            <div className="grid grid-cols-4 gap-2 sm:grid-cols-6" aria-busy="true">
              {Array.from({ length: 12 }, (_, index) => (
                <Skeleton key={index} className="aspect-square w-full" />
              ))}
            </div>
          ) : isError ? (
            <Alert tone="danger">{t("people.faces.loadError", "Faces could not be loaded.")}</Alert>
          ) : faces.length === 0 ? (
            <p className="text-fg-muted">
              {t("people.faces.empty", "No faces have been detected for this person.")}
            </p>
          ) : (
            <ul className="grid grid-cols-4 gap-2 sm:grid-cols-6">
              {faces.map((face) => {
                const faceId = face.face_id ?? 0;
                const crop = face.has_crop ? assetUrls.getFaceCropUrl(personId, faceId) : null;
                const isChosen = chosen.has(faceId);
                return (
                  <li key={faceId} className="relative">
                    <button
                      type="button"
                      aria-pressed={isChosen}
                      aria-label={
                        face.is_representative
                          ? t("people.faces.coverFace", "Face {{id}}, the cover", { id: faceId })
                          : t("people.faces.face", "Face {{id}}", { id: faceId })
                      }
                      disabled={faceId <= 0 || busy}
                      onClick={() => toggle(faceId)}
                      className={cx(
                        "block aspect-square w-full cursor-pointer overflow-hidden rounded-sm bg-bg-sunken transition-transform duration-fast ease-enter",
                        isChosen && "scale-[0.94] ring-2 ring-accent",
                      )}
                    >
                      {crop ? (
                        <img src={crop} alt="" loading="lazy" className="size-full object-cover" />
                      ) : (
                        <span className="text-caption text-fg-subtle">
                          {t("people.faces.missingCrop", "No crop")}
                        </span>
                      )}
                    </button>
                    {face.is_representative ? (
                      <Star
                        aria-hidden="true"
                        className="pointer-events-none absolute top-1 left-1 size-3.5 fill-on-media text-on-media"
                      />
                    ) : null}
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </Dialog>

      <Dialog
        open={open && step === "move"}
        onOpenChange={(next) => !next && setStep(null)}
        title={t("people.moveFace.bulkTitle", "Move selected faces")}
        description={t(
          "people.moveFace.bulkDescription",
          "Choose the person these faces belong to.",
        )}
        dismissible={!isMoving}
        error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
        primaryAction={{
          label: t("people.moveFace.bulkConfirm", "Move faces"),
          onClick: () => void move(),
          pending: isMoving,
          disabled: !targetIds[0],
        }}
        cancelLabel={t("common.cancel", "Cancel")}
      >
        <PersonPicker excludeIds={[personId]} selectedIds={targetIds} onChange={setTargetIds} />
      </Dialog>

      <ConfirmDialog
        open={open && step === "remove"}
        onOpenChange={(next) => !next && setStep(null)}
        tone="danger"
        title={t("people.removeFace.bulkTitle", "Remove {{count}} faces from this person?", {
          count: selected.length,
        })}
        description={t(
          "people.removeFace.bulkDescription",
          "The faces will no longer belong to this person. The original assets are not changed.",
        )}
        confirmLabel={t("people.removeFace.bulkConfirm", "Remove faces")}
        pending={isRemoving}
        onConfirm={() => void remove()}
      />
    </>
  );
}
