import { memo, useCallback, useMemo, useState } from "react";
import { Button, Dialog, Field, Input } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { MapComponent } from "../../../../map";
import type { AssetLocationBBox } from "../../../../model/filter";
import { centerToBBox, EMPTY_LOCATION_BBOX, isZeroBBox } from "../filterState";
import { getCurrentLocationCapability } from "./locationCapability";
import { SectionShell } from "./SectionShell";

interface LocationSectionProps {
  locked: boolean;
  /** `undefined` means "anywhere" — the inputs then show the empty bbox. */
  value: AssetLocationBBox | undefined;
  onValueChange: (bbox: AssetLocationBBox | undefined) => void;
  /** Tells the host panel that this section's map dialog is open, so the panel stays. */
  onDialogOpenChange?: (open: boolean) => void;
}

export const LocationSection = memo(function LocationSection({
  locked,
  value,
  onValueChange,
  onDialogOpenChange,
}: LocationSectionProps) {
  const bbox = value ?? EMPTY_LOCATION_BBOX;
  const onBBoxChange = onValueChange;
  const [mapModalOpen, setMapModalState] = useState(false);
  const setMapModalOpen = useCallback(
    (open: boolean) => {
      setMapModalState(open);
      onDialogOpenChange?.(open);
    },
    [onDialogOpenChange],
  );
  const [locationRadiusKm, setLocationRadiusKm] = useState(5);
  const [locationCenterLat, setLocationCenterLat] = useState(0);
  const [locationCenterLon, setLocationCenterLon] = useState(0);
  const [locating, setLocating] = useState(false);
  const [locationError, setLocationError] = useState<string | null>(null);
  const { t } = useI18n();
  const currentLocationCapability = getCurrentLocationCapability();
  const currentLocationUnavailableMessage =
    currentLocationCapability === "secure-context-required"
      ? t("assets.filterTool.locationSection.secure_context_required", {
          defaultValue: "Current location requires HTTPS or localhost.",
        })
      : currentLocationCapability === "unsupported"
        ? t("assets.filterTool.locationSection.current_location_unsupported", {
            defaultValue: "Current location is not supported by this browser.",
          })
        : null;

  const setCurrentLocationAsCenter = useCallback(() => {
    const capability = getCurrentLocationCapability();
    if (capability !== "available") {
      setLocationError(
        capability === "secure-context-required"
          ? t("assets.filterTool.locationSection.secure_context_required", {
              defaultValue: "Current location requires HTTPS or localhost.",
            })
          : t("assets.filterTool.locationSection.current_location_unsupported", {
              defaultValue: "Current location is not supported by this browser.",
            }),
      );
      return;
    }

    setLocating(true);
    setLocationError(null);
    navigator.geolocation.getCurrentPosition(
      (position) => {
        const { latitude, longitude } = position.coords;
        setLocationCenterLat(latitude);
        setLocationCenterLon(longitude);
        setLocating(false);
      },
      () => {
        setLocating(false);
        setLocationError(
          t("assets.filterTool.locationSection.current_location_error", {
            defaultValue: "Could not access your current location.",
          }),
        );
      },
      { enableHighAccuracy: false, maximumAge: 30_000, timeout: 10_000 },
    );
  }, [t]);

  const computeBBoxFromCenter = useCallback(() => {
    const newBBox = centerToBBox(locationCenterLat, locationCenterLon, locationRadiusKm);
    onBBoxChange(newBBox);
  }, [locationCenterLat, locationCenterLon, locationRadiusKm, onBBoxChange]);

  const previewCenter = useMemo<[number, number]>(() => {
    if (!isZeroBBox(bbox)) {
      return [(bbox.north + bbox.south) / 2, (bbox.east + bbox.west) / 2];
    }
    return [locationCenterLat, locationCenterLon];
  }, [bbox, locationCenterLat, locationCenterLon]);

  const previewBounds = isZeroBBox(bbox) ? undefined : bbox;

  const coordinateField = (key: keyof AssetLocationBBox, label: string) => (
    <Input
      size="sm"
      type="number"
      aria-label={label}
      placeholder={label}
      step="0.000001"
      disabled={locked}
      value={bbox[key]}
      onChange={(event) => onBBoxChange({ ...bbox, [key]: Number(event.target.value) })}
    />
  );

  return (
    <>
      <SectionShell
        title={t("assets.filterTool.locationSection.title")}
        active={Boolean(value) && !isZeroBBox(bbox)}
        onClear={() => onValueChange(undefined)}
        locked={locked}
      >
        <div className="flex flex-col gap-2">
          <div className="grid grid-cols-2 gap-2">
            {coordinateField("north", t("assets.filterTool.locationSection.north_placeholder"))}
            {coordinateField("south", t("assets.filterTool.locationSection.south_placeholder"))}
            {coordinateField("east", t("assets.filterTool.locationSection.east_placeholder"))}
            {coordinateField("west", t("assets.filterTool.locationSection.west_placeholder"))}
          </div>

          <div className="flex items-center gap-2">
            <Button size="sm" disabled={locked} onClick={() => setMapModalOpen(true)}>
              {t("assets.filterTool.locationSection.pick_on_map")}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              disabled={locked || locating || currentLocationCapability !== "available"}
              title={currentLocationUnavailableMessage ?? undefined}
              onClick={setCurrentLocationAsCenter}
            >
              {locating
                ? t("assets.filterTool.locationSection.locating", { defaultValue: "Locating…" })
                : t("assets.filterTool.locationSection.use_current_location")}
            </Button>
          </div>
          {locationError || currentLocationUnavailableMessage ? (
            <p className="text-caption text-warning" role="status">
              {locationError ?? currentLocationUnavailableMessage}
            </p>
          ) : null}
        </div>
      </SectionShell>

      <Dialog
        open={mapModalOpen}
        onOpenChange={setMapModalOpen}
        title={t("assets.filterTool.locationSection.modal_title")}
        description={t("assets.filterTool.locationSection.modal_description")}
        size="sm"
        hideCancel
        primaryAction={{
          label: t("assets.filterTool.locationSection.done"),
          variant: "ink",
          onClick: () => setMapModalOpen(false),
        }}
      >
        <div className="flex flex-col gap-3">
          <div className="grid grid-cols-2 gap-2">
            <Field label={t("assets.filterTool.locationSection.center_lat")}>
              <Input
                size="sm"
                type="number"
                step="0.000001"
                value={locationCenterLat}
                onChange={(event) => setLocationCenterLat(Number(event.target.value))}
              />
            </Field>
            <Field label={t("assets.filterTool.locationSection.center_lon")}>
              <Input
                size="sm"
                type="number"
                step="0.000001"
                value={locationCenterLon}
                onChange={(event) => setLocationCenterLon(Number(event.target.value))}
              />
            </Field>
            <Field label={t("assets.filterTool.locationSection.radius_km")} className="col-span-2">
              <Input
                size="sm"
                type="number"
                min={0.1}
                step={0.1}
                value={locationRadiusKm}
                onChange={(event) => setLocationRadiusKm(Number(event.target.value))}
              />
            </Field>
          </div>

          <div className="flex items-center gap-2">
            <Button
              size="sm"
              disabled={locating || currentLocationCapability !== "available"}
              title={currentLocationUnavailableMessage ?? undefined}
              onClick={setCurrentLocationAsCenter}
            >
              {locating
                ? t("assets.filterTool.locationSection.locating", { defaultValue: "Locating…" })
                : t("assets.filterTool.locationSection.use_current_location")}
            </Button>
            <Button size="sm" onClick={computeBBoxFromCenter}>
              {t("assets.filterTool.locationSection.generate_bbox")}
            </Button>
          </div>
          {locationError || currentLocationUnavailableMessage ? (
            <p className="text-caption text-warning" role="status">
              {locationError ?? currentLocationUnavailableMessage}
            </p>
          ) : null}

          <div>
            <p className="mb-2 text-caption text-fg-subtle">
              {t("assets.filterTool.locationSection.preview_map")}
            </p>
            <div className="h-40 w-full overflow-hidden rounded-md border border-border">
              <MapComponent
                center={previewCenter}
                zoom={previewBounds ? 10 : 3}
                height="100%"
                rounded={false}
                boundsOverlay={previewBounds}
              />
            </div>
            <p className="mt-2 text-caption text-fg-muted tabular-nums">
              {t("assets.filterTool.locationSection.bbox_coords", {
                north: bbox.north.toFixed(6),
                south: bbox.south.toFixed(6),
                east: bbox.east.toFixed(6),
                west: bbox.west.toFixed(6),
              })}
            </p>
          </div>
        </div>
      </Dialog>
    </>
  );
});
