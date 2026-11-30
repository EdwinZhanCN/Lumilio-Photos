import type { TFunction } from "i18next";
import type { Duration } from "../../model/format.ts";
import type { TimeLeft } from "../../model/transfer-meter.ts";

/** A rounded time left as words: "about 40 seconds", never a ticking countdown. */
export function timeLeftText(t: TFunction, left: TimeLeft): string {
  switch (left.unit) {
    case "moment":
      return t("upload.tray.timeLeft.moment", "A few seconds");
    case "seconds":
      return t("upload.tray.timeLeft.seconds", "About {{count}} seconds", { count: left.value });
    case "minutes":
      return t("upload.tray.timeLeft.minutes", "About {{count}} minutes", { count: left.value });
    case "hours":
      return t("upload.tray.timeLeft.hours", "About {{count}} hours", { count: left.value });
  }
}

/** How long a finished transfer took, as words. */
export function durationText(t: TFunction, duration: Duration): string {
  switch (duration.unit) {
    case "seconds":
      return t("upload.tray.duration.seconds", "{{count}} seconds", { count: duration.value });
    case "minutes":
      return t("upload.tray.duration.minutes", "{{count}} minutes", { count: duration.value });
    case "hours":
      return t("upload.tray.duration.hours", "{{count}} hours", { count: duration.value });
  }
}
