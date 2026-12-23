# Chinese landing page: sources

## Photographs

Every photograph is a WebP derivative of one of six Unsplash photos, used under the Unsplash License. The other files are crops of the same photo; the two cut-outs have the background removed.

| Unsplash photo | Files |
| --- | --- |
| `photo-1470770841072-f978cf4d019e` | `lake.webp`, `lake-cabin.webp`, `lake-peak.webp` |
| `photo-1507525428034-b723cf961d3e` | `beach.webp`, `beach-sun.webp`, `beach-surf.webp`, `beach-palms.webp` |
| `photo-1474511320723-9a56873867b5` | `fox.webp`, `fox-face.webp`, `fox-cutout.webp` |
| `photo-1444464666168-49d633b86797` | `kingfisher.webp`, `kingfisher-head.webp`, `kingfisher-cutout.webp` |
| `photo-1524504388940-b1c1722653e1` | `portrait.webp` |
| `photo-1516035069371-29a1b244cc32` | `camera.webp` |

## Drawings

Lumi, in `site/docs/.vitepress/components/landing/lumi.ts`, is the project's own pixel art. The other drawings are SVG in the same directory.

## Headings

`/fonts/landing-round.woff2` is Chiron GoRound TC (npm `@fontsource-variable/chiron-goround-tc` 5.3.2) at weight 750, cut down to the characters in the page's headings and buttons. Its licence, the SIL Open Font License 1.1, is in `/fonts/LICENSE.txt`. A character that is missing from the file falls back to the system font, so new heading text needs a new cut.

The manual's headings use the same font at the same weight, in `/fonts/heading-latin.woff2` and `/fonts/heading-cjk.woff2`. `site/scripts/heading-font.py` cuts both from the manual's h1 to h3 headings and moves six Chinese punctuation marks to where Simplified text sets them; `site/scripts/docs-checks.ts` fails when a heading needs a character that they lack.
