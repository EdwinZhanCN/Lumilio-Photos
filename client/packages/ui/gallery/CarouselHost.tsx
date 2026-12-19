// lumilio-ui/carousel on its own: four slides on a media surround, their
// thumbnails under them, and the slide shown, which the host owns.
import { mount, signal, Text, View } from "nsh";
import { Window } from "nsh/desktop";
import { MediaCarousel, MediaCarouselSlide, MediaCarouselThumbnail, MediaCarouselThumbnails, MediaCarouselTrack } from "lumilio-ui/carousel";

const SLIDES = ["Dune", "Harbor", "Glacier", "Canyon"];
/** A one-pixel picture per slide (a thumbnail needs a source; headless runs never load it). */
const pixel = "data:image/gif;base64,R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw==";

function Host() {
  const index = signal(1);
  return (
    <View class="flex-1 bg-media-surround">
      <MediaCarousel label="Stack" index={index()} onChange={(next) => index.set(next)}>
        <View class="flex-1">
          <MediaCarouselTrack width={480} height={240}>
            <Each of={SLIDES}>
              {(name, i) => (
                <MediaCarouselSlide label={`${i() + 1} of ${SLIDES.length}`} width={480} height={240}>
                  <View class="flex-1 items-center justify-center">
                    <Text class="text-lg text-on-media">{name()}</Text>
                  </View>
                </MediaCarouselSlide>
              )}
            </Each>
          </MediaCarouselTrack>
          <Text class="p-2 text-sm text-on-media-muted">{`Shown ${SLIDES[index()]}`}</Text>
        </View>
        <MediaCarouselThumbnails label="Members" index={index()}>
          <Each of={SLIDES}>{(name, i) => <MediaCarouselThumbnail index={i()} label={name()} src={pixel} />}</Each>
        </MediaCarouselThumbnails>
      </MediaCarousel>
    </View>
  );
}

mount(() => <Window id="carousel">{Host}</Window>);
