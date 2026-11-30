# Decision: The product tone is a light table; three page grammars; daisyUI and the theme gallery go

Status: accepted, 2026-11-30. Not yet implemented; sequenced by
[the UI system plan](../../docs/exec-plans/active/ui-system.md). The tone and
every page target are specified in [DESIGN.md](../../docs/DESIGN.md), which
this decision replaced in full. The owner delegated every open choice.

## Problem

The interface had no organising rule. The owner named Settings and the
Assets timeline as right, and Server Monitor and Storage as wrong, and could
not judge the rest. The earlier `DESIGN.md` said "calm, dense, operational"
and "avoid decorative gradients" while the app's most elaborate pages were
decorative, so it guided nothing. A component layer alone (the first form of
the plan) would have made the existing pages consistent without making them
good.

## Evidence

### The running app (2026-11-30, `dev` at 3a11ad1, demo seed of 301 assets)

Every main route was rendered and reviewed in Light and Dark.

- **Photos** works because nothing competes with the photographs: one thin
  header row, a small date label, a justified wall.
- **Settings** works because it has one grammar: a section label with a
  sentence on the left, a group of rows on the right, each row a name, a
  line of fact, a state, and one way in.
- **Server Monitor** has three unrelated treatments in three tabs. Processing
  shows ten cards, nine of them reading "0 … Idle", beside a 3D tray
  illustration and six more stat tiles; the one stage retrying is styled
  like the rest. ML shows five 100-cell grids, all empty. Capabilities shows
  a single node on an orbit around the logo, with the real facts in a small
  card.
- **Storage** is one nine-column table holding one row, with numbers styled
  as underlined links, a "Not scanned" badge with no next step, nine actions
  behind an overflow, no path, no capacity, and a history that prints
  `create_repository` and `web:user:1`.
- The undecided pages share the Monitor's faults in smaller form: Home's
  statistics use four hues and rings for percentages; the Collections hub
  repeats the sidebar as rails and shows places as gradient tiles labelled
  with geohashes; Utilities is eight gradient tiles each holding one word;
  Studio opens on a landing page of tool cards; every event is titled
  "Event"; four different empty-state designs exist; the sign-in warning is
  yellow text on a yellow tint; the top bar shows a purple "0".
- Chrome uses three accents (orange, blue, purple) and neutrals at chroma
  0.008–0.022, which reads as peach beside photographs.

The common thread in what the owner likes is a nameable rule per page; in
what the owner rejects, an assembly of treatments.

### Published practice

- **Operational pages.** Dashboards should answer "what needs attention"
  first, then detail (Few, *Why Most Dashboards Fail*; Shneiderman's
  "overview first, zoom and filter, details on demand"). Length and position
  with the number beat gauges, donuts, and area; decoration that adds no
  meaning should go
  ([NN/g](https://www.nngroup.com/articles/dashboards-preattentive/)).
  Animation should be brief and for feedback only
  ([NN/g](https://www.nngroup.com/articles/animation-purpose-ux/)). An empty
  status panel should say that all is well
  ([NN/g](https://www.nngroup.com/articles/empty-state-interface-design/)).
  Well-regarded queue tools (Sidekiq, [Oban Web](https://oban-web.hexdocs.pm/overview.html),
  [Temporal](https://docs.temporal.io/web-ui)) are tables with state counts
  as filters and retry on the row; none draws a decorative pipeline. Immich
  users report counters that cannot tell "working" from "stuck"
  ([issue](https://github.com/immich-app/immich/issues/23750)). Storage
  managers show status, then a row per location with a capacity figure and
  health, and offer repair only when the state calls for it
  ([TrueNAS](https://www.truenas.com/docs/scale/25.04/scaleuireference/storage/),
  [Synology](https://kb.synology.com/en-me/DSM/tutorial/Drive_in_abnormal_statuses)).
- **Photo libraries.** The chronological grid is the home; Apple merged
  curated content into it in iOS 18 and
  [reversed that](https://techcrunch.com/2025/06/09/after-user-backlash-apple-brings-back-tabs-to-the-photos-app-in-ios-26/).
  Justified rows, quiet date headers, a right-edge scrubber, a selection bar
  that replaces the toolbar, and a black viewer with a side info panel are
  shared by Google Photos and Immich
  ([Immich source](https://github.com/immich-app/immich/tree/main/web/src/lib/components/timeline)).
  Immich's thumbnails are square at rest and its album detail has no hero.
  Richness is spent on covers, people, places, and memories; timeline,
  utilities, and admin stay plain. Sidebars list collections directly.
- **Neutral surround.** Imaging tools use achromatic grey because the
  surround shifts perceived brightness and saturation
  ([darktable](https://docs.darktable.org/usermanual/development/en/module-reference/utility-modules/darkroom/color-assessment/));
  Apple advises monochrome bars around rich content
  ([HIG](https://developer.apple.com/design/human-interface-guidelines/color)).
  Radix keeps tinted greys at very low chroma; Linear's 2026 refresh moved
  to "a warmer gray … less saturated" and warns that too warm looks muddy
  ([Linear](https://linear.app/now/behind-the-latest-design-refresh)).
- **Where expression goes.** Carbon separates productive from expressive
  and confines the latter to "occasional, important moments"
  ([Carbon](https://carbondesignsystem.com/elements/typography/style-strategies/)).
  Google's Material 3 Expressive research adds that expression never beats
  basic function and that breaking familiar patterns lowered usability
  ([Google Design](https://design.google/library/expressive-material-design-google-research)).
  Delight used alone is shallow
  ([NN/g](https://www.nngroup.com/articles/theory-user-delight/)).
- **Density and motion.** Dense product UI sits at 13–14 px body with a
  12 px floor (Primer, Carbon, Ant Design for Chinese), controls of 28–32 px,
  radii of 3–6 px for controls and about 12 px for panels
  ([Primer](https://primer.style/product/primitives/size/)), and motion of
  roughly 100–250 ms with shorter exits
  ([Atlassian](https://atlassian.design/foundations/motion/applying-motion),
  [NN/g](https://www.nngroup.com/articles/animation-duration/)).
- **Assistant.** Products converge on an invoked, dismissible side panel
  (GitHub Copilot, Linear, Microsoft 365). Apple's guidance asks for a
  non-AI fallback
  ([HIG](https://developer.apple.com/design/human-interface-guidelines/generative-ai));
  Google added a classic-search toggle to Ask Photos after complaints.
- **Customisable boards.** Few people change defaults, and free-form widget
  grids carry known usability problems
  ([NN/g](https://www.nngroup.com/reports/customization-features/)).

Limits of the evidence: Google Photos web details, thumbnail gap sizes, and
Lightroom's rationale were found only in secondary sources; the chroma
ceiling for a "neutral" warm grey is an inference from Radix's values, not a
published threshold; no study compares a side panel with a floating dock for
an assistant.

## Decision

1. **Tone: the light table.** Quiet, exact, ordered, warm by a hair. Five
   testable rules (one grammar per page; photographs are the only pictures;
   orange means "here"; say it in a sentence before drawing it; nothing
   moves unless something changed).
2. **Three grammars.** Table (pages of photographs, modelled on Photos),
   Ledger (pages of facts, modelled on Settings), Workbench (pages around
   one object). Every page is assigned exactly one.
3. **Five moments and three marks** hold all expression (see "Amended").
   They are media-driven or mark-driven; none is an illustration.
4. **Information architecture.** Assets is the home page. The Home board and
   the Collections hub are retired. Storage and Processing become sections
   of Settings, in the Ledger grammar. Upload becomes a dialog and a tray.
   The assistant becomes a right panel. Studio is entered from a photograph.
5. **Primary actions are ink, not orange.** The accent is reserved for
   selection, focus, the active entry, and progress. Info blue and the
   purple secondary are removed.
6. **daisyUI is removed at the end of the migration.** Primitives in
   `@lumilio/ui` are styled with Tailwind utilities on the project's own
   tokens. This reverses the plan's first decision D1, which kept daisyUI
   for its themes and class library. With a tone of its own, the product
   needs control of control height, radius, focus, and depth that daisyUI's
   component classes make awkward; and the theme gallery, daisyUI's main
   remaining value, is itself retired.
7. **Two themes.** Light and Dark, plus follow-system.

## Amended 2026-11-30

Two parts of the first version were decided without enough evidence and were
corrected the same day after the owner questioned them.

- **The timeline stays "Assets".** The first version renamed it "Photos",
  copied from consumer photo apps. The page holds every asset type (the demo
  catalog has 260 photographs, 6 videos, and 35 audio files, and the grid has
  an audio tile), the system's nouns are Asset (资源) and Repository
  (资源库), and 86 English strings already say "asset". A page label that is
  false for a third of what it can show breaks the tone's own rule that every
  label is exact. The same reflex had replaced "assets" with "items" in
  counts; that is reverted. The review also found that Asset is missing from
  the terminology registry and that the Chinese sidebar label for Assets is
  资源库, the registered word for Repository.
- **Music is kept, not rebuilt.** The first verdict rested on the empty
  Playlists tab, a 479-line stylesheet, and other products' conventions. Seen
  with data, the album tiles, track table, and docked player already follow
  the Table and Ledger grammars. What changes is listed in `DESIGN.md`.
- **The moments were redrawn.** The first list of seven was mostly restraint
  described as expression ("the wall", "covers"), and the owner found the
  result monotonous. There are now five designed moments (the time ruler,
  into an asset and back, Developing, contact sheets, best matches) and
  three small marks, each admitted by four tests stated in `DESIGN.md`. The
  correction keeps the earlier one: none of them is an illustration, and
  none sits on an operational page.
- **Lumen Intelligence became a sixth moment, replacing the orbit.** The
  owner asked for a living interface there. The orbit could not be it: its
  own feature doc says the layout "encodes no hardware, latency, or
  performance topology", it turns at one speed whether a node is idle,
  working, or failing, and with the usual single node it is an empty circle.
  A first replacement, one lane of thumbnails per capability, was a table
  with pictures and the owner found it dull. The adopted design is the map
  of meaning: the embedding space itself, with unread assets waiting at the
  edge and flying to their place as they are understood. This required replacing the test
  "never on an operational page" with "every movement is caused by a real
  event"; the old wording was a proxy for that.
- **Icons were cut back too far, then given two tiers.** The first version
  removed page-title icons and the coloured tiles in Settings and left only
  line icons in the text colour, which contributed to the monotony. The owner
  proposed a layered tier of the project's own icons over a stock tier. The
  adopted split is by meaning: nouns of the product are drawn in the owner's
  layered style, verbs are Lucide. The layered tier uses one colour at
  several opacities instead of the style's paired palette, so it adds
  material without adding a hue and rule 3 stands; a test drawing of twelve
  icons confirmed it reads well in neutral and in the accent. Semantic hues
  per icon were rejected because the sidebar would become the most colourful
  thing beside the photographs.
- **Upload shows its speed with one graph, copied from a proven design.** A
  first design ran a strip of just-sent thumbnails through the tray with four
  numbers changing every frame. The owner found it dizzying and impractical:
  it needed thumbnails made in the browser, which cannot decode RAW or most
  HEIC. It was replaced by the detailed view of the Windows file copy dialog:
  a graph that fills as the job completes, whose height is the throughput at
  each point, with a line for the speed now. Microsoft's own account of that
  dialog gives the reasoning adopted here: show what is known with
  confidence, treat time remaining as a low-confidence estimate, remove
  confirmations, and keep every job in one place.
- **Motion gained a second job.** Besides the moments, Feedback is specified
  as small confirmations on every control, including one layer of a
  navigation icon moving once when the pointer rests on it. It was first
  tied to selection; the owner pointed out that icons animate on hover, and
  the reason holds: at the click the eye has already left for the page. The
  first motions were also arbitrary (a dot moving inside a pin, a head
  without its body). They were redone from a reading of Animate UI's icon
  sources: a real moving part does its real action and holds, an object
  with none moves whole about where it is held, and nothing inside a rigid
  object moves by itself.
- **Rule 2 now says "the person's media"**, so that album artwork and video
  frames are pictures and an audio asset has a defined tile.

## Alternatives that lost

- **Keep the registry of existing "signature surfaces" (Monitor visuals,
  pyramid, Music styling, gradient tiles, Home board).** This was the
  previous turn's proposal. It preserved effort already spent, but most of
  those surfaces express decoration rather than the product, and the owner
  named the most elaborate one as a counter-example.
- **A richer, more expressive tone (Material 3 Expressive, glass, large
  radii).** The research behind it measured mobile consumer apps; the
  criticism of Liquid Glass and of iOS 18 Photos is about exactly this
  product category; and colour and motion in chrome compete with the user's
  photographs.
- **A fully achromatic interface.** Safest for colour judgement and what
  professional editors do, but indistinguishable from other tools. A warm
  neutral at chroma 0.002–0.006 plus one accent keeps identity at negligible
  cost, and the surfaces that touch a single photograph (viewer, Studio) are
  achromatic anyway.
- **Orange primary buttons.** White text on the accent reaches only about
  3.8:1, and an orange button on most pages spends the accent on something
  that is not "where you are".
- **Storage and Processing as top-level destinations.** They are visited
  when something needs attention; the sidebar's status line covers that
  case, and living beside Settings gives them the one grammar the owner
  already trusts.
- **Keep the stock daisyUI themes as an option.** Thirty palettes cannot all
  satisfy the neutral-surround and single-accent rules, and each new
  component would need checking against all of them.

## Consequences

- The Rive processing tray and the Monitor visual-media work
  ([Rive runtime](2026-09-10-rive-processing-tray-runtime.md),
  [visual media](2026-09-12-monitor-visual-media.md),
  [stage grid](2026-09-22-processing-stage-grid.md)) are superseded for
  presentation when the plan's Processing phase lands. Their data contracts
  (the processing snapshot API, what counts as a stage) stand.
- Navigation labels change (Processing, Favourites, Insights) and go
  through the terminology registry.
- Route changes need redirects: `/assets` to `/`, `/storage` and
  `/server-monitor` into Settings, `/collections` to Albums.
- User-configured themes other than `lumilio` and `lumilio-dark` fall back to
  follow-system.
