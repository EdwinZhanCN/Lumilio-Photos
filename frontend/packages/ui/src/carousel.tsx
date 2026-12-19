// lumilio-ui/carousel: a media carousel on nsh/base's Carousel parts, for a
// bounded set of pictures shown one at a time (a stack's members). The
// carousel owns the scrolling (the platform's own: a finger, the wheel and
// the touchpad move the slides in the same frame and snap to one per
// fling), the keys while it has the focus (←/→, Home/End), what screen
// readers hear, and the thumbnails' indicator, which springs to the slide
// shown. Every slide is a live view: a library-wide pager is a paging
// List instead. A separate entry, so screens without one do not link it.
import { Carousel, CarouselContent, CarouselItem, CarouselPagination, CarouselPaginationItem } from "nsh/base";
import { effect, Image, Scroll, signal, untracked, type ScrollRef } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { motion } from "./motion";

const focusRing = "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";
/** A thumbnail's size and the row's gap and padding, in points (size-12, gap-1.5, px-4). */
const THUMB = 48;
const THUMB_GAP = 6;
const ROW_PADDING = 16;

/**
 * The carousel: `index` is the slide shown, which the app owns; a swipe, a
 * thumbnail or a key reports the next one with `onChange`. Its parts
 * (`MediaCarouselTrack`, `MediaCarouselThumbnails`) may sit anywhere inside
 * it, around the app's own layout.
 */
export function MediaCarousel(props: { label: string; index: number; onChange: (index: number) => void; children?: JSX.Element }) {
  return (
    <Carousel accessibilityLabel={props.label} index={props.index} onChange={({ index }) => props.onChange(index)} class="flex-1">
      {props.children}
    </Carousel>
  );
}

/** The slides' viewport: no scroll bar, snapping to each slide. */
export function MediaCarouselTrack(props: { width: number; height: number; children?: JSX.Element }) {
  return <CarouselContent style={{ width: props.width, height: props.height }}>{props.children}</CarouselContent>;
}

/** One slide, the size of the track; `label` names its place and what it shows ("2 of 5: IMG_2.jpg"). */
export function MediaCarouselSlide(props: { label: string; width: number; height: number; children?: JSX.Element }) {
  return (
    <CarouselItem accessibilityLabel={props.label} style={{ width: props.width, height: props.height }}>
      {props.children}
    </CarouselItem>
  );
}

/**
 * The filmstrip under the slides: a thumbnail per slide on a media panel,
 * the one shown framed by an accent indicator that springs between them
 * (at once with reduced motion). A row longer than the panel scrolls, and
 * keeps the thumbnail of `index` in view.
 */
export function MediaCarouselThumbnails(props: { label: string; index: number; children?: JSX.Element }) {
  let scroll: ScrollRef | undefined;
  const viewport = signal(0);
  // Keeps the thumbnail of the slide shown in view (the row scrolls only
  // when it is longer than the panel; the platform clamps the offset).
  effect(() => {
    const width = viewport();
    const index = props.index;
    if (width <= 0) return;
    const center = ROW_PADDING + index * (THUMB + THUMB_GAP) + THUMB / 2;
    untracked(() => scroll?.scrollTo({ x: Math.max(0, center - width / 2), animated: true }));
  });
  return (
    <Scroll
      horizontal
      scrollbar={false}
      ref={(node: ScrollRef) => (scroll = node)}
      onLayout={(e) => viewport.set(e.bounds.size.width)}
      class="border-t border-on-media-border bg-media-panel"
      contentClass="grow items-center justify-center"
    >
      <CarouselPagination
        accessibilityLabel={props.label}
        class="flex-row gap-1.5 px-4 py-2"
        indicatorClass="inset-y-2 rounded-md bg-accent"
      >
        {props.children}
      </CarouselPagination>
    </Scroll>
  );
}

/** A thumbnail that shows slide `index`; `label` names it (its file name). */
export function MediaCarouselThumbnail(props: { index: number; label: string; src: string }) {
  return (
    <CarouselPaginationItem
      index={props.index}
      accessibilityLabel={props.label}
      class={`size-12 rounded-md p-0.5 opacity-60 ${motion.opacity} hover:opacity-90 selected:opacity-100 active:opacity-80 ${focusRing}`}
    >
      <Image src={props.src} accessibilityElementsHidden class="flex-1 rounded-sm bg-media-panel" style={{ objectFit: "cover" }} />
    </CarouselPaginationItem>
  );
}
