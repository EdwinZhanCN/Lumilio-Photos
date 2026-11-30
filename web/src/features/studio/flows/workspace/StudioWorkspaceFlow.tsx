import React, { useCallback, useState } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { Button, ThemeScopeProvider } from "@lumilio/ui";
import { PhotoPickerDialog } from "@/features/assets/picker";
import { WorkbenchPage } from "@/components/page";
import { useI18n } from "@/lib/i18n";
import { StudioEditor, type StudioEditorActivity } from "../editor/StudioEditor";
import { recordRecentEdit } from "../../state/recentEdits";

/**
 * The `/studio` route. An asset in the URL (`?assetId=`, which is where the
 * viewer's Edit action sends the person) opens the editor on it; with none,
 * Studio asks for one on the surround. The open asset is owned by the URL, so
 * a refresh or a shared link restores the editor.
 */
export function StudioEditMvp(): React.JSX.Element {
  const { t } = useI18n();
  const navigate = useNavigate();
  const location = useLocation();
  const [searchParams, setSearchParams] = useSearchParams();
  const assetId = searchParams.get("assetId");
  const [pickerOpen, setPickerOpen] = useState(false);

  // Back returns to where the person came from; a link opened cold has no
  // earlier entry in this app, so it falls back to the assets wall.
  const handleBack = useCallback(() => {
    if (location.key !== "default") void navigate(-1);
    else void navigate("/assets");
  }, [location.key, navigate]);

  const handlePicked = useCallback(
    (id: string) => {
      setPickerOpen(false);
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          next.set("assetId", id);
          return next;
        },
        { replace: true },
      );
    },
    [setSearchParams],
  );

  const handleActivity = useCallback((activity: StudioEditorActivity) => {
    recordRecentEdit({
      assetId: activity.assetId,
      name: activity.name,
      width: activity.width,
      height: activity.height,
    });
  }, []);

  if (assetId) {
    return (
      <div className="h-full overflow-hidden">
        <StudioEditor
          key={assetId}
          assetId={assetId}
          onBack={handleBack}
          onActivity={handleActivity}
        />
      </div>
    );
  }

  return (
    <ThemeScopeProvider theme="dark">
      <div data-theme="dark" className="h-full overflow-hidden" data-screen-label="Studio">
        <WorkbenchPage surround="surround">
          <div className="flex h-full flex-col items-start justify-center gap-4 p-6">
            <p className="text-body text-on-media">
              {t("studio.empty.sentence", { defaultValue: "Choose an asset to edit." })}
            </p>
            <Button variant="ink" onClick={() => setPickerOpen(true)}>
              {t("studio.empty.action", { defaultValue: "Choose asset" })}
            </Button>
          </div>
        </WorkbenchPage>
        <PhotoPickerDialog
          open={pickerOpen}
          onOpenChange={setPickerOpen}
          scopeId="studio:editor"
          title={t("studio.pickPhoto", { defaultValue: "Choose an asset to edit." })}
          // No composition filter: the editor's working source comes from the
          // server export endpoint, which decodes RAW via its embedded preview,
          // so every photo is editable regardless of component makeup.
          initialFilters={{ type: "PHOTO" }}
          lockedFields={["type"]}
          onSelect={handlePicked}
        />
      </div>
    </ThemeScopeProvider>
  );
}
