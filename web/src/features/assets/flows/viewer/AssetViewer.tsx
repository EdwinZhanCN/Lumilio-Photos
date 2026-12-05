import { useMemo, useRef, useEffect, useState, useCallback, useLayoutEffect } from "react";
import { Swiper, SwiperSlide } from "swiper/react";
import { Virtual } from "swiper/modules";
import { ChevronLeft, ChevronRight, ImageOff } from "lucide-react";
import { ErrorBoundary } from "react-error-boundary";
import "swiper/css";
import { Drawer, IconButton, OverlayLayer, ThemeScopeProvider } from "@lumilio/ui";
import { SidePanel, WorkbenchPage } from "@/components/page";
import { useI18n } from "@/lib/i18n.tsx";
import type { Asset } from "@/lib/http-commons";
import { $api } from "@/lib/http-commons/queryClient";
import FullScreenBasicInfo from "./info/FullScreenBasicInfo";
import { useViewerContextContributor } from "./useViewerContextContributor";
import MediaViewer from "./media/MediaViewer";
import { normalizeSpeciesPredictions, parseSpeciesPrediction } from "./fieldGuide";
import { AssetFieldGuide } from "./AssetFieldGuide";
import { AssetSimilarRail } from "./AssetSimilarRail";
import { AssetViewerActions } from "./AssetViewerActions";
import { ViewerBar, type ViewerPosition } from "./ViewerBar";
import { ViewerFilmstrip } from "./ViewerFilmstrip";
import { NARROW_QUERY, REDUCED_MOTION_QUERY, useMediaQuery } from "./useMediaQuery";
import { formatCaptureStamp } from "./formatCapture";
import {
  boxOf,
  playClose,
  playOpenFade,
  playOpenFlight,
  playOpenGhost,
  tileFor,
  type OpenGhost,
} from "./viewerTransition";

export interface AssetViewerProps {
  photos: Asset[];
  initialSlide: number;
  slideIndex?: number;
  onClose: () => void;
  onNavigate: (assetId: string) => void;
  onAssetUpdate?: (updatedAsset: Asset) => void;
  onAssetDelete?: (deletedAssetId: string) => void;
  /** `photos` is one stack: the viewer shows a filmstrip of its members and counts within it. */
  stack?: boolean;
  /** The place of the open asset in the whole collection, when the caller knows it. */
  position?: ViewerPosition;
  /** Overrides the user's setting; the open and close movement becomes an opacity change. */
  prefersReducedMotion?: boolean;
}

type AssetWithSpecies = Asset & {
  species_predictions?: unknown;
};

const NON_SWIPING =
  "button, input, textarea, select, option, .swiper-no-swiping, [data-media-player], media-player, .vds-video-layout, .vds-audio-layout, .vds-controls, .vds-slider, [data-media-slider]";

/** Another layer (dialog, menu, popover) owns the keyboard while one of these is open. */
const LAYER_OPEN = '[role="dialog"], [role="alertdialog"], [role="menu"]';

const AssetViewer = ({
  photos,
  initialSlide,
  slideIndex,
  onClose,
  onNavigate,
  onAssetUpdate,
  onAssetDelete,
  stack = false,
  position,
  prefersReducedMotion,
}: AssetViewerProps) => {
  const rootRef = useRef<HTMLDivElement>(null);
  const swiperRef = useRef<any>(null);
  const closingRef = useRef(false);
  const flightPlayedRef = useRef(false);
  const imageRef = useRef<HTMLImageElement | null>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const ghostRef = useRef<OpenGhost | null>(null);
  const openedAssetIdRef = useRef<string | undefined>(undefined);
  const systemReducedMotion = useMediaQuery(REDUCED_MOTION_QUERY);
  const reducedMotion = prefersReducedMotion ?? systemReducedMotion;
  const narrow = useMediaQuery(NARROW_QUERY);
  const [showInfo, setShowInfo] = useState(false);
  const [showSimilar, setShowSimilar] = useState(false);
  const [currentAsset, setCurrentAsset] = useState(() => {
    const index = slideIndex !== undefined ? slideIndex : initialSlide;
    return photos[index] || photos[0] || null;
  });
  const [activeIndex, setActiveIndex] = useState(
    slideIndex !== undefined ? slideIndex : initialSlide,
  );
  const [activeComponentId, setActiveComponentId] = useState<string | undefined>(
    currentAsset?.asset_id,
  );
  if (openedAssetIdRef.current === undefined) openedAssetIdRef.current = currentAsset?.asset_id;
  const activeComponentQuery = $api.useQuery(
    "get",
    "/api/v1/assets/{id}",
    {
      params: { path: { id: activeComponentId ?? "" } },
    },
    {
      enabled: Boolean(
        activeComponentId && currentAsset?.asset_id && activeComponentId !== currentAsset.asset_id,
      ),
      staleTime: 60_000,
    },
  );
  const activeAsset =
    activeComponentId === currentAsset?.asset_id
      ? currentAsset
      : (activeComponentQuery.data ?? null);
  useViewerContextContributor(activeAsset?.asset_id ?? currentAsset?.asset_id);
  const { t, i18n } = useI18n();
  const fieldGuideAssetQuery = $api.useQuery(
    "get",
    "/api/v1/assets/{id}",
    {
      params: {
        path: { id: activeAsset?.asset_id ?? "" },
        query: {
          include_thumbnails: false,
          include_tags: false,
          include_albums: false,
          include_species: true,
          include_ocr: false,
          include_faces: false,
        },
      },
    },
    {
      enabled: Boolean(activeAsset?.asset_id),
      staleTime: 60_000,
    },
  );
  const fieldGuideAsset = fieldGuideAssetQuery.data;

  const slides = useMemo(() => {
    return photos.map((photo) => ({
      asset: photo,
      assetId: photo.asset_id!,
    }));
  }, [photos]);
  const speciesPredictions = useMemo(
    () =>
      normalizeSpeciesPredictions(
        fieldGuideAsset?.species_predictions ??
          (activeAsset as AssetWithSpecies | null)?.species_predictions,
      ),
    [activeAsset, fieldGuideAsset?.species_predictions],
  );
  const parsedSpeciesPredictions = useMemo(
    () =>
      speciesPredictions
        .map(parseSpeciesPrediction)
        .filter((item): item is NonNullable<typeof item> => Boolean(item))
        .slice(0, 3),
    [speciesPredictions],
  );
  const isFieldGuideLoading =
    fieldGuideAssetQuery.isLoading && parsedSpeciesPredictions.length === 0;

  const onSlideChange = (swiper: any) => {
    if (closingRef.current) return;
    const idx = swiper.activeIndex;
    setActiveIndex(idx);
    const assetId = slides[idx]?.assetId;
    if (assetId && assetId !== currentAsset?.asset_id) onNavigate(assetId);
    if (photos[idx]) setCurrentAsset(photos[idx]);
  };

  const toggleInfo = useCallback(() => {
    setShowInfo((visible) => !visible);
  }, []);
  const openSimilar = useCallback(() => {
    setShowSimilar(true);
  }, []);

  /** The real image takes over from the ghost once both have arrived. */
  const revealImage = useCallback(() => {
    const ghost = ghostRef.current;
    if (!ghost) return;
    ghostRef.current = null;
    void ghost.arrived.then(() => {
      if (imageRef.current) imageRef.current.style.opacity = "";
      ghost.release();
    });
  }, []);

  // The page falls to black as the viewer mounts, and the tile's own picture
  // starts flying to the image's place in the same frame.
  useLayoutEffect(() => {
    const root = rootRef.current;
    if (!root) return;
    playOpenFade(root);
    // The viewer is a layer of its own: it takes the keyboard focus, as a modal does.
    root.focus({ preventScroll: true });
    const stage = stageRef.current;
    const opened = photos.find((photo) => photo.asset_id === openedAssetIdRef.current);
    if (!stage || !opened || opened.type !== "PHOTO") return;
    const box = boxOf(stage);
    // MediaViewer insets the picture by 24 px (p-6).
    const inset = { x: box.x + 24, y: box.y + 24, w: box.w - 48, h: box.h - 48 };
    const ghost = playOpenGhost({
      root,
      stage: inset,
      tile: tileFor(openedAssetIdRef.current),
      aspect: opened.width && opened.height ? opened.width / opened.height : undefined,
      original: { width: opened.width ?? undefined, height: opened.height ?? undefined },
      reducedMotion,
    });
    if (!ghost) return;
    ghostRef.current = ghost;
    flightPlayedRef.current = true;
    // A picture that never loads must not leave the ghost behind.
    const fallback = window.setTimeout(() => revealImage(), 1500);
    return () => {
      window.clearTimeout(fallback);
      ghost.release();
    };
    // Mount only: the movement belongs to opening.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Without a ghost, the image itself grows from the tile once it is in place.
  const handleImageLoad = useCallback(
    (image: HTMLImageElement) => {
      if (closingRef.current || !image.isConnected) return;
      if (ghostRef.current) {
        revealImage();
        return;
      }
      if (flightPlayedRef.current) return;
      flightPlayedRef.current = true;
      playOpenFlight({
        image,
        tile: tileFor(openedAssetIdRef.current),
        reducedMotion,
      });
    },
    [reducedMotion, revealImage],
  );
  const setActiveImage = useCallback((image: HTMLImageElement | null) => {
    imageRef.current = image;
    // While the ghost is in the air the real image waits underneath it.
    if (image && ghostRef.current) image.style.opacity = "0";
  }, []);

  // The image returns to its own tile while the page leaves, once.
  const handleClose = useCallback(() => {
    if (closingRef.current) return;
    closingRef.current = true;
    const root = rootRef.current;
    if (!root) {
      onClose();
      return;
    }
    const tile = tileFor(currentAsset?.asset_id);
    void playClose({
      root,
      image: imageRef.current,
      tile,
      reducedMotion,
    }).then(() => {
      onClose();
      // Focus returns to the tile the picture returned to.
      tile
        ?.querySelector<HTMLElement>('[role="button"], a, button')
        ?.focus({ preventScroll: true });
    });
  }, [currentAsset?.asset_id, onClose, reducedMotion]);

  const slideBy = useCallback((delta: -1 | 1) => {
    const swiper = swiperRef.current?.swiper;
    if (!swiper) return;
    if (delta < 0) swiper.slidePrev();
    else swiper.slideNext();
  }, []);

  // Sync swiper to external slideIndex when it changes
  useEffect(() => {
    if (slideIndex !== undefined && swiperRef.current) {
      const swiper = swiperRef.current.swiper;
      if (swiper && swiper.activeIndex !== slideIndex) {
        // A person's swipe already moved Swiper. Any other change of index
        // (the route, the filmstrip, the similar rail) is a jump, not a slide.
        swiper.slideTo(slideIndex, Math.abs(swiper.activeIndex - slideIndex) === 1 ? undefined : 0);
      }
    }
  }, [slideIndex]);

  // Update currentAsset when photos or slideIndex/initialSlide changes
  useEffect(() => {
    const index = slideIndex !== undefined ? slideIndex : initialSlide;
    if (photos[index] && photos[index].asset_id !== currentAsset?.asset_id) {
      setCurrentAsset(photos[index]);
      setActiveIndex(index);
    }
  }, [photos, slideIndex, initialSlide, currentAsset?.asset_id]);

  useEffect(() => {
    setActiveComponentId(currentAsset?.asset_id);
  }, [currentAsset?.asset_id]);

  useEffect(() => {
    setShowSimilar(false);
  }, [currentAsset?.asset_id]);

  // Escape closes the viewer and the arrows move through it, unless a dialog,
  // menu, or text field is using the key.
  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented) return;
      if (event.key === "Escape") {
        if (document.querySelector(LAYER_OPEN)) return;
        handleClose();
        return;
      }
      if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
      if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
      if (document.querySelector(LAYER_OPEN)) return;
      const target = event.target as HTMLElement | null;
      if (
        target?.closest(
          'input, textarea, select, [contenteditable="true"], [role="slider"], media-player',
        )
      ) {
        return;
      }
      slideBy(event.key === "ArrowLeft" ? -1 : 1);
    };

    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [handleClose, slideBy]);

  const handleAssetUpdate = (updatedAsset: Asset) => {
    if (updatedAsset.asset_id === currentAsset?.asset_id) {
      setCurrentAsset(updatedAsset);
    }
    if (onAssetUpdate) {
      onAssetUpdate(updatedAsset);
    }
  };

  const handleAssetDelete = useCallback(
    (assetId: string) => {
      onAssetDelete?.(assetId);
      handleClose();
    },
    [handleClose, onAssetDelete],
  );

  const takenTime = currentAsset?.taken_time || currentAsset?.upload_time;
  const title = takenTime
    ? formatCaptureStamp(
        takenTime,
        currentAsset?.capture_offset_minutes,
        i18n.resolvedLanguage || i18n.language,
        "short",
      )
    : (currentAsset?.original_filename ?? "");
  const resolvedPosition: ViewerPosition | undefined =
    position ??
    (stack && photos.length > 0 ? { index: activeIndex, total: photos.length } : undefined);
  const hasPrev = activeIndex > 0;
  const hasNext = activeIndex < photos.length - 1;

  const infoContent = activeAsset ? (
    <div className="flex flex-col gap-4">
      <FullScreenBasicInfo asset={activeAsset} onAssetUpdate={handleAssetUpdate} />
      <AssetFieldGuide
        loading={isFieldGuideLoading}
        error={fieldGuideAssetQuery.isError}
        predictions={parsedSpeciesPredictions}
      />
    </div>
  ) : null;

  const footer =
    showSimilar || stack ? (
      <>
        <AssetSimilarRail
          open={showSimilar}
          queryAssetId={currentAsset?.asset_id}
          carouselAssets={photos}
          onNavigate={onNavigate}
          onClose={() => setShowSimilar(false)}
        />
        {stack ? (
          <ViewerFilmstrip
            assets={photos}
            activeAssetId={currentAsset?.asset_id}
            onSelect={(index) => swiperRef.current?.swiper?.slideTo(index)}
          />
        ) : null}
      </>
    ) : undefined;

  return (
    <OverlayLayer level="lightbox">
      <ThemeScopeProvider theme="dark">
        <div
          ref={rootRef}
          data-theme="dark"
          role="region"
          tabIndex={-1}
          aria-label={t("assets.viewer.label", "Asset viewer")}
          className="fixed inset-0 z-lightbox outline-none"
        >
          <WorkbenchPage
            surround="black"
            bar={
              <ViewerBar title={title} position={resolvedPosition} onClose={handleClose}>
                <AssetViewerActions
                  asset={activeAsset}
                  deleteTarget={currentAsset}
                  showInfo={showInfo}
                  onToggleInfo={toggleInfo}
                  onFindSimilar={openSimilar}
                  onAssetUpdate={handleAssetUpdate}
                  onAssetDelete={handleAssetDelete}
                />
              </ViewerBar>
            }
            panel={
              showInfo && !narrow && infoContent ? (
                <SidePanel
                  title={t("assets.viewer.info", "Info")}
                  width={360}
                  onMedia
                  onClose={toggleInfo}
                >
                  {infoContent}
                </SidePanel>
              ) : null
            }
            footer={footer}
          >
            <div ref={stageRef} className="relative h-full w-full">
              <Swiper
                ref={swiperRef}
                modules={[Virtual]}
                spaceBetween={50}
                slidesPerView={1}
                virtual
                noSwiping={true}
                noSwipingClass="swiper-no-swiping"
                noSwipingSelector={NON_SWIPING}
                onSlideChange={onSlideChange}
                initialSlide={slideIndex !== undefined ? slideIndex : initialSlide}
                className="h-full w-full overscroll-x-contain"
              >
                {slides.map((slide, index) => (
                  <SwiperSlide key={slide.assetId} virtualIndex={index} className="h-full">
                    {({ isActive }) => (
                      <ErrorBoundary
                        fallback={
                          <div className="flex h-full w-full flex-col items-start justify-center gap-2 p-6 text-on-media-muted">
                            <ImageOff className="size-5" aria-hidden />
                            <p className="text-body">
                              {t("assets.mediaViewer.media_not_available")}
                            </p>
                          </div>
                        }
                      >
                        <MediaViewer
                          asset={slide.asset}
                          isActive={isActive}
                          selectedAssetId={isActive ? activeComponentId : slide.asset.asset_id}
                          onSelectedAssetChange={isActive ? setActiveComponentId : undefined}
                          imageRef={isActive ? setActiveImage : undefined}
                          onImageLoad={
                            isActive && slide.assetId === openedAssetIdRef.current
                              ? handleImageLoad
                              : undefined
                          }
                        />
                      </ErrorBoundary>
                    )}
                  </SwiperSlide>
                ))}
              </Swiper>

              {hasPrev && (
                <div className="absolute inset-y-0 left-0 z-10 flex w-20 items-center justify-start pl-3 opacity-0 transition-opacity duration-base ease-enter focus-within:opacity-100 hover:opacity-100 pointer-coarse:hidden">
                  <IconButton
                    onMedia
                    size="lg"
                    label={t("common.previous")}
                    icon={<ChevronLeft />}
                    className="bg-scrim"
                    onClick={() => slideBy(-1)}
                  />
                </div>
              )}
              {hasNext && (
                <div className="absolute inset-y-0 right-0 z-10 flex w-20 items-center justify-end pr-3 opacity-0 transition-opacity duration-base ease-enter focus-within:opacity-100 hover:opacity-100 pointer-coarse:hidden">
                  <IconButton
                    onMedia
                    size="lg"
                    label={t("common.next")}
                    icon={<ChevronRight />}
                    className="bg-scrim"
                    onClick={() => slideBy(1)}
                  />
                </div>
              )}
            </div>
          </WorkbenchPage>

          <Drawer
            open={showInfo && narrow && Boolean(infoContent)}
            onOpenChange={setShowInfo}
            side="bottom"
            title={t("assets.viewer.info", "Info")}
          >
            {infoContent}
          </Drawer>
        </div>
      </ThemeScopeProvider>
    </OverlayLayer>
  );
};

export default AssetViewer;
