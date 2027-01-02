# Design

It describes the product as built: the client (`client/`) is built to it. A
change to this document is a product decision and lands with the change that
makes the client follow it. How the client builds and enforces it is in
[client/ARCHITECTURE.md](../client/ARCHITECTURE.md). Where a target shows a
fact the server does not know, the page keeps its designed form and shows the
fact as unavailable: it never invents a number.

## 1. Tone: the light table

Lumilio Photos is a place where a person keeps the photographs they own. The
interface is a **light table**: a neutral, evenly lit surface where pictures
are laid out, with exact labels beside them. The photographs are the only
colour and the only decoration. Everything the app says about itself (where
files live, what is being processed, what failed) is written like an archive
label: short, exact, in plain words.

It is drawn in one of two **looks**, chosen in Appearance: **Lumi**, the
default, which puts the colours of the product's icon around the photographs,
and **Light Table**, which puts nothing there. Both are the light table
described here: the same pages, words, facts, moments and motion, and the same
neutral walls, viewer and Studio. [Two looks](#two-looks) holds everything they
do differently; the rest of this document holds for both.

Four words describe it, in priority order when they conflict:

1. **Quiet.** The interface never competes with a photograph.
2. **Exact.** Every number, state, and label is true, specific, and placed
   where it will be looked for.
3. **Ordered.** A page has one organising rule that a person can name.
4. **Warm by a hair.** Neutrals lean slightly warm and one orange accent
   marks where you are. Nothing else is tinted. (Light Table. Lumi's colours
   stay on the parts of the app that hold no photographs.)

## 2. Five rules

Anyone can check a screen against these without design training.

1. **One grammar per page.** Every page is a Table, a Ledger, or a Workbench
   (section 3). A page that mixes them, or follows none, is wrong.
2. **The person's media are the only pictures.** Photographs, video frames,
   and album artwork. No illustrations, gradients, 3D objects, decorative
   charts, or icon tiles. A tile, cover, or hero shows the person's media or
   it does not exist. The one exception is Lumi, who stands for Lumi Agent
   (section 3).
3. **Orange means "here".** The accent marks the selected item, the focused
   control, the active navigation entry, and work in progress. It is never a
   background, a heading colour, or a decoration. Primary buttons are ink,
   not orange. There is no second accent: no blue, no purple.
4. **Say it in a sentence before drawing it.** A status page opens with one
   sentence that answers "does anything need me?". A number appears only
   with its unit and its meaning. A quantity is drawn, if at all, as a
   straight bar with its numbers. No gauges, donuts, waffles, or orbits.
5. **Nothing moves unless something changed.** Motion acknowledges an action
   or a state change and then stops. Nothing loops, pulses, or floats.

### Two looks

Rules 1, 4 and 5 hold in both looks. Lumi departs from the other two, in these
places only:

| | Light Table | Lumi |
| --- | --- | --- |
| Neutrals | hue 75, warm by a hair | white, with violet-grey surfaces and ink |
| Accent, for "here" | orange | violet; still never a page's background or a decoration |
| Parts of the app | one colour for all | each part has a blade of the icon's fan: Assets yellow; Explore orange; Collections blue; Music pink; Lumi Agent purple; Utilities, Trash and Settings grey |
| Sidebar | icons in `fg-muted`; the active row has the accent bar and `accent-soft` | every icon in its part's colour; the active row is filled with it, without a bar |
| The app's own headings | Inter 600 | a rounded face in one weight |
| Corners | 4, 6, 10 px | 6, 10, 14 px |
| Entry pages | the column alone, centred | a tile beside the column (a low band above it under 900 px), a different colour for each first-run step |
| An empty collection | one icon, a title, a sentence | its part's tile: the title and sentence, blank prints, and Lumi |
| Public share | title and facts on the page, the mark in the footer | title, facts and Download on the yellow tile, Lumi in the footer |
| Lumi Agent's panel | a plain header | a purple header |

- **Photographs stay on neutral ground.** No tile, blade or Lumi stands on or
  beside a photograph: the walls, the viewer, Studio, the map of meaning, the
  time jump and selection are drawn alike in both looks. A share's tile stands
  above its wall, never behind it.
- **A blade says which part you are in**, and nothing else. It is a ground with
  the part's own ink on it or a sidebar icon, never a status, a button or a
  link.
- **The tile is for a collection that holds nothing yet.** A search or a filter
  without results, a feature that is turned off and a failure keep the plain
  empty state.
- **The rounded face is for the app's own words**: page titles, empty states,
  entry pages, the product's name. A name a person gave, or a file brought with
  it (an album, a person, a track, a share), keeps the body face, and so does
  every dialog.
- **A drawing is blank prints and Lumi**, flat, in the tile's own colour. It
  shows where photographs will be; it never imitates one.

## 3. Three grammars

### Table: pages made of media

Assets, an album, an event, a person, a place, a tag, a folder, favourites,
trash, search results, a public share.

- The media grid runs edge to edge inside the content column. Justified
  rows, target row height 220 px, 2 px gaps, square corners.
- One header row: title and item count on the left, at most four quiet
  controls on the right (sort, scope, filter, select). Nothing else sits
  above the first photograph.
- The grid holds every kind of asset. A video shows its poster frame with
  its duration at the bottom right. An audio asset shows its embedded artwork
  as a square tile, with its duration the same way; without artwork it is a
  `bg-sunken` sleeve set in type: the track's own title (from its tags, not
  its file name), the artist beneath it, and the duration and format at the
  foot. No icon stands in for a picture.
- Date headers are archive labels: 11 px, medium weight, muted. The toolbar
  date control names the month in view and opens every year of the collection.
- Selecting replaces the header row with a selection bar: count, the bulk
  actions, close. A selected thumbnail insets and gains an accent ring.
- Index pages of collections (albums, events, places) use cover tiles: one
  photograph, 4 px radius, title and count as text **below** the picture,
  never over it. People are circles. No gradient scrims, no stacked-paper
  effects, no hover zoom.
- A collection's detail page has a typographic header (title, one line of
  facts, actions) and then the grid. No hero image.

### Ledger: pages made of facts

Every Settings section, Storage, Processing, Users, Shared links, Utilities,
Folders index, Tags index, Duplicates, Insights, notifications. The Settings
page that exists today is the model.

- A page is a column of **sections**. On wide screens a section has its
  label and a one-sentence description in a left column (240 px) and its
  content on the right; on narrow screens the label stacks above.
- Content is a **group**: a hairline-bordered list of rows, 10 px radius, no
  shadow. A row is 44 px (56 px with a description): a name, optionally one
  sentence that explains what the thing is, then on the right its facts in
  cells, a state badge when the state is not normal, and at most one action.
  Rare actions go in an overflow menu. Destructive actions sit last in a
  group or in the overflow, never beside the primary action.
- A fact that every row has is a column. Cells sit at the same position in
  every row of a group, numerals are tabular and right-aligned, and the
  group gains a header row in `label` type as soon as it has two cells. No
  zebra striping, no cards around a table.
- A status page begins with a status sentence, then an **attention** group
  that exists only while something needs the person, then the full detail.
  The healthy state is said in words ("Everything is processed").
- Zero is quiet. A zero count is muted text; a row with nothing to report
  shows its name and a dash, not a badge.
- State is a word with an icon. It takes a colour only when it is a warning
  or a failure. "Idle", "Available", "Active" are plain muted text.
- A status sentence is a real sentence, with a verb and a full stop.
- Technical strings (paths, hosts, identifiers) are monospace and are shown
  only where a person needs to copy or recognise them. Internal action names
  and actor identifiers are never shown; history reads as sentences.

### Placing facts

No character ever joins two facts: no middle dot, bullet, pipe, slash, or
dash. A separator is what is left when nobody decided how two facts relate.
Decide the relation and use its form.

| The relation | Its form |
| --- | --- |
| A name and what qualifies it | two lines: the name, then the qualifier in `caption` beneath (the viewer shows the date, then "7,735 of 7,766") |
| A count that belongs to a title | the number after the title, muted, set apart by space and weight ("Assets 301") |
| Facts every item of a list has | a column each (see Ledger) |
| Several measurements of one object | a **spec strip**: equal fixed slots on one line, a dash in the slot of a missing value, so the eye learns where each measurement lives |
| A property and its value | a **definition list**: a label column in `fg-subtle`, a value column |
| A kind or format | a neutral outlined **badge** (RAW, PNG, Video) |
| A state | a state badge, per the Ledger rules |
| When something happened | a **timestamp** in the trailing cell: relative text, the exact time on hover |
| A place in a hierarchy | a breadcrumb with chevrons |
| What a thing is | one static sentence under its name |
| What is going on | a sentence |

### Workbench: pages built around one object

The asset viewer, Studio, the Places map, duplicate review, Lumi
Intelligence.

- The object fills the page. Panels dock to the edges and never float over
  the object. Closing all panels leaves only the object and one thin bar.
- The surround is achromatic so that colour judgement is not biased: black
  in the viewer in both themes; the neutral `canvas` grey in Studio and the
  map of meaning, which follow the app theme.
- Tools are icons with tooltips in one bar; properties are a spec strip and a definition list
  in a 360 px side panel.

### Moments

Most of the interface is plain on purpose. Six places are designed to be
remarkable, and three small marks are kept. A moment earns its place by
passing all four tests: it is made from the person's own media or a true
number; it carries information, so it does not wear out; it sits on the path
walked most or at a point the person cares about; and every movement in it
is caused by a real event. The last test replaced "never on an operational
page": a status page may be alive when its liveliness is the status.

| Moment | Serves | Form |
| --- | --- | --- |
| The time jump | moving through years of a large collection | A quiet date control in the toolbar names the month in view. Opening it shows every year as a row of twelve months, each cell as dark as that month was busy, with the open month marked by the accent ring. Choosing a month moves the wall there. At rest the wall has no ruler; a date hint appears at the right edge only while the wall is scrolling. |
| Into an asset and back | the step taken more than any other | The thumbnail itself grows to its place in the viewer while the page falls to black (240 ms), and on closing it returns to its own tile, with the wall scrolled to wherever that tile now is. No other effect accompanies it. |
| Arriving | upload, scanning, first run | A new asset appears in the wall as soon as the Server has read it (its metadata, so it arrives at its own capture date), as a soft field of its own colours that says Processing while the Server is still making its thumbnail, and comes up into the picture once, by itself, when the thumbnail is ready. An asset that failed stays a neutral tile with a warning mark. Progress is the person's pictures arriving. First-run setup ends on this wall filling in. Nothing is decoded in the browser for this: the colour and the thumbnail both come from the Server. |
| Contact sheets | looking back at Events | An Event, which the system assembled, is a contact sheet: one large frame and three small ones chosen from different moments of it. An Album, which a person made, keeps the single cover they chose. The form says who made the collection. An Event's page opens with its route drawn once as a thin line on a muted map strip when two or more of its assets have a location. |
| Best matches | search by meaning | Results are the same wall with the best matches in a taller first row (about 1.5 times the normal row). Relevance is shown by size; no scores or labels sit on the pictures. Without Image Semantic Analysis the taller row does not exist. |

| The map of subjects | Subjects: finding one's way through a collection nobody has sorted | The collection laid out by meaning: every asset the viewer owns, placed by Image Semantic Analysis so that assets with similar meaning sit together, on the achromatic `canvas`. From far out the assets are squares of their own average colour, and each subject shows one of its pictures as a cover with its name and count under it, larger for a larger subject. Choosing a subject, on the map or in the list beside it, moves the map to it and dims the rest; closer in every asset is its picture, and a press opens it. Closing the viewer comes back to the map as it was. Assets not yet read wait along the bottom edge as points in their own colour; when one is understood it flies to its place (about 700 ms), and lands with one accent ring. The canvas redraws only while something is changing. |

| The island | asking Lumi Agent from the top bar | The search field and the agent's prompt are one surface. Turning the agent on, the pill keeps its place; asking, its rim carries a light round the border while the agent works and breathes amber while an approval waits, and it opens on a spring into the steps of the run, each a pill that grows into its card. The panel's composer, steps, and approval card are built from the same parts, so a run looks the same wherever it is watched. |

Kept as small marks: the colour-fan logo (sidebar, sign-in, public shares),
Lumi (below), and the expanded music player (a background taken from
the artwork, with a contrast guard). The logo and Lumi are the only
multi-colour elements.

Each moment plays once per event. None loops, and under reduced motion each
becomes an opacity change or nothing. A moment may run longer than the
motion tokens when the movement itself is the information, as an arrival on
the map is.

#### Lumi

Lumi is a pixel rabbit and the face of Lumi Agent: the one place where the
interface is lively for its own sake. The Agent is the only thing here that
answers back, so it may have a character. Nothing else does. (The look named
after it borrows the rabbit, not its behaviour.)

- **Where.** In colour in two places, the island's leading slot and the
  Agent panel's header, one Lumi in each. Everywhere else the Agent is a noun
  like any other and takes the tier-one `ai` icon, which is Lumi's silhouette:
  the answer step, the viewer's Ask button, Settings. Lumi never stands on or
  beside a photograph. In Light Table it stands in no empty state or page
  either; the Lumi look draws it on the tiles of [Two looks](#two-looks), still.
- **The pose is the state.** It changes when the Agent does and at no other
  time.

  | The Agent | Pose |
  | --- | --- |
  | is ready | idle |
  | is listening for a prompt in the island | curious, one ear tipped |
  | is working | jumping, until the run ends |
  | waits for an approval | surprised, with one hop |
  | has just done what was asked | happy, with two hops, for 1.6 s; then idle, or curious in the island |
  | cannot be used | asleep |

  A run that was stopped, refused, or failed is not celebrated, and neither is
  one that ended earlier. The words beside Lumi always say the state too.
- **How it is drawn.** A 12 by 12 grid at 2 px a cell, so 24 px, and only ever
  a whole number of pixels a cell. The colours are the artwork's own and are
  the same in both themes: an off-white body, dark eyes, a pink nose. A 1 px
  outline in the eyes' colour holds the body on a light surface and disappears
  into a dark one. No tile, circle, or shadow sits behind it.
- **How it moves.** A hop is one cell high and has no frames between: Lumi is
  on the ground or off it. Under reduced motion only the pose changes.

Everything else that exists today for visual interest is retired
(section 7).

## 4. Tokens

Each look has two themes: Light and Dark, with a "follow system" setting. The
stock theme gallery is removed: a product tone cannot hold across thirty
palettes, and tinted themes bias how photographs are seen.

### Colour

The roles are the same in both looks. Light Table's values follow; its neutrals
share hue 75 at a chroma low enough to read as neutral beside photographs.

| Role | Light | Dark | Use |
| --- | --- | --- | --- |
| `bg` | `oklch(99% 0.002 75)` | `oklch(17% 0.003 75)` | page |
| `bg-sunken` | `oklch(97% 0.003 75)` | `oklch(14% 0.003 75)` | sidebar, table head, wells |
| `bg-raised` | `oklch(100% 0 0)` | `oklch(21% 0.003 75)` | menus, popovers, dialogs |
| `border` | `oklch(91% 0.004 75)` | `oklch(28% 0.004 75)` | hairlines, group outlines |
| `border-strong` | `oklch(83% 0.005 75)` | `oklch(36% 0.005 75)` | control outlines |
| `fg` | `oklch(22% 0.006 75)` | `oklch(93% 0.004 75)` | text, ink buttons |
| `fg-muted` | `oklch(46% 0.006 75)` | `oklch(72% 0.005 75)` | secondary text |
| `fg-subtle` | `oklch(54% 0.005 75)` | `oklch(62% 0.005 75)` | captions, labels |
| `fg-faint` | `oklch(70% 0.005 75)` | `oklch(48% 0.005 75)` | disabled, placeholders, zero values |
| `accent` | `oklch(62% 0.16 50)` | `oklch(74% 0.14 58)` | selection ring, focus ring, active marker, progress |
| `accent-text` | `oklch(52% 0.13 48)` | `oklch(78% 0.13 60)` | links, the selected label |
| `accent-soft` | `oklch(95% 0.03 60)` | `oklch(27% 0.04 60)` | selected row background |
| `danger` | `oklch(55% 0.19 27)` | `oklch(70% 0.17 25)` | failures, destructive confirm |
| `warning` | `oklch(52% 0.10 75)` | `oklch(80% 0.13 82)` | needs attention |
| `success` | `oklch(50% 0.12 150)` | `oklch(74% 0.13 150)` | a completed action, briefly |
| `media-black` | `oklch(0% 0 0)` | same | viewer surround |
| `media-surround` | `oklch(24% 0 0)` | same | behind album artwork before it is painted |
| `canvas` | `oklch(91% 0 0)` | `oklch(24% 0 0)` | Studio and the map of meaning |
| `on-media` | `oklch(100% 0 0)` | same | controls drawn over a photograph |
| `scrim` | `oklch(0% 0 0 / 0.5)` | same | behind `on-media` controls and dialogs |

Measured contrast against `bg` and `bg-sunken`: `fg` 16.8 and 15.9;
`fg-muted` 6.9 and 6.5; `fg-subtle` 4.9 and 4.6; `accent-text` 5.6 and 5.3;
`danger`, `warning`, `success` above 5.1 (light). Dark: `fg` 15.6,
`fg-muted` 7.7, `fg-subtle` 5.3. `fg-faint` is below 4.5 by design and never
carries information a person must read.

Status colours appear on an icon and its word, never as a filled surface
larger than a badge. There is no info blue and no secondary hue.

Lumi's values, for the roles that differ (the media roles, `canvas` and `scrim`
do not):

| Role | Light | Dark |
| --- | --- | --- |
| `bg` | `#ffffff` | `#17161a` |
| `bg-sunken` | `#f4f3f6` | `#111013` |
| `bg-raised` | `#ffffff` | `#222126` |
| `border` | `#e6e4ea` | `#302e36` |
| `border-strong` | `#c6c3cc` | `#4a4753` |
| `fg` | `#2b2140` | `#e9e6ef` |
| `fg-muted` | `#5b5568` | `#b1acbd` |
| `fg-subtle` | `#706a7d` | `#928d9f` |
| `fg-faint` | `#a8a3b2` | `#6b6676` |
| `accent`, `accent-text` | `#6a35c9` | `#cdb0ff` |
| `accent-soft` | `#efe6ff` | `#352a49` |
| `danger` | `#a02e09` | `#ff9c75` |
| `warning` | `#785000` | `#ffd84a` |
| `success` | `#05694b` | `#5febb6` |

Each part has a ground, an ink for the words and icon on it, and a colour for
its icon at rest (`part-<name>`, `-fg`, `-icon`, `-rest`). Ground and ink are
the same in both themes, except `system`'s.

| Part | Ground | Ink | Icon at rest, light | Icon at rest, dark |
| --- | --- | --- | --- | --- |
| `assets` | `#ffd84a` | `#4a2e00` | `#b37a00` | `#ffd84a` |
| `explore` | `#ff8a5c` | `#4a1204` | `#d9521d` | `#ff8a5c` |
| `collections` | `#6ccbfa` | `#063a55` | `#1f8fc9` | `#6ccbfa` |
| `music` | `#ff9fe3` | `#5a0b49` | `#dd4fb1` | `#ff9fe3` |
| `lumi` | `#be93ff` | `#2a0b57` | `#8a4fe6` | `#be93ff` |
| `system` | `#d8d7db`, dark `#4a4753` | `#2b2140`, dark `#e9e6ef` | `#706a7d` | `#b1acbd` |

Measured contrast against `bg` and `bg-sunken`, light: `fg` 15.1 and 13.6;
`fg-muted` 7.1 and 6.5; `fg-subtle` 5.2 and 4.7; `accent-text` 7.1 and 6.4;
`danger`, `warning`, `success` above 6.0. Dark: `fg` 14.6, `fg-muted` 8.2,
`fg-subtle` 5.6. Every ink is above 6.5 on its ground, and every icon at rest
above 3.2 on the sidebar.

### Type

| Token | Size / line | Weight | Use |
| --- | --- | --- | --- |
| `label` | 11 / 16 | 500 | archive labels: date headers, column heads, section eyebrows; Latin text is upper-case with 0.06 em tracking |
| `caption` | 12 / 16 | 400 | captions, helper text, badges |
| `body` | 14 / 20 | 400 | everything by default |
| `body-strong` | 14 / 20 | 500 | row names, button labels |
| `title` | 16 / 24 | 600 | section and dialog titles |
| `page` | 20 / 28 | 600 | the page title |
| `display` | 28 / 36 | 600 | first run only |

Inter for Latin; the system face for Chinese (PingFang SC, Microsoft YaHei,
Noto Sans SC), with body line height 22 px when the language is Chinese.
`ui-monospace` at 12.5 px for technical strings. Tabular numerals on every
count, size, date, and duration. Three weights: 400, 500, 600. No other
sizes, no arbitrary values. Light Table has no display typeface. In Lumi the
app's own headings (`page`, `display`, an empty state's title, the product's
name) use a rounded one, Chiron GoRound TC at weight 750 under the name
`LumilioRound`, cut to the characters those headings use.

### Shape, space, depth

- Radius: `sm` 4 px (badges, checkboxes, cover tiles), `md` 6 px (controls,
  menu items), `lg` 10 px (groups, menus, popovers, dialogs), `full`
  (people, switches, scrubber); 6, 10 and 14 px in Lumi. Timeline thumbnails are square.
- Controls are 32 px high by default, 28 px in dense toolbars and tables,
  40 px on first-run screens only. Hit targets are at least 28 px.
- Space is a 4 px grid. Page gutter 24 px. Between sections 32 px. Between a
  label and its group 8 px.
- Structure is drawn with hairlines and spacing. Shadows exist at two levels
  only, both for floating layers: `overlay` (menus, popovers, tooltips) and
  `modal` (dialogs). Nothing in the page flow has a shadow.
- Icons come in two tiers (see Icons below). Neither sits on a filled or
  coloured tile.
- Focus: a 2 px `accent` ring with a 2 px offset on every interactive
  element, the same everywhere.

### Icons

Two tiers, split by what the icon stands for.

| | Tier one | Tier two |
| --- | --- | --- |
| Stands for | a noun of the product: a place you go or a kind of thing you keep | a verb or a control |
| Examples | Assets, Events, People, Subjects, Places, Map, Albums, Folders, Tags, Favourites, Pinboard, Music, Utilities, Trash, Settings, Storage, Processing, Lumi Intelligence, Repository, Storage Location, the asset types, the four capabilities, Lumi Agent | search, upload, download, share, edit, close, more, sort, filter, chevrons, checks |
| Drawn | by this project, in the layered style: filled rounded silhouettes on a 16-unit grid, two or three translucent planes and an inset rim, no strokes | Lucide line icons, 1.75 stroke |
| Appears | navigation, section and row labels in Ledgers, kind badges, one per empty state | inside buttons and menus |
| Sizes | 16 px, and 32 px for an empty state; whole multiples only, so edges stay sharp | 16 px |

- **Tier one has no hue of its own.** (Lumi's sidebar gives it one: its part's.) Every plane is the current text colour
  at a different opacity (about 0.34 for a body, 0.62 for a front plane, 1
  for the key mark, and a 0.16 rim), so one drawing serves both themes and
  inherits its state from the text around it. It is `fg-muted` at rest and
  `accent-text` when it marks where you are. This is what lets it add
  material to the surface without breaking rule 3: its depth is light
  passing through layers, not a palette. The drawing rules are in the header
  of `client/packages/ui/icons/tier-one.ts`.
- **The tier follows the meaning, not the place.** A noun is never used as a
  button's action icon and a verb is never drawn in the layered style. A
  favourite toggle is a verb (a Lucide heart that fills); the Favourites
  entry is a noun.
- **The `ai` icon is Lumi in one colour**: the idle pose of section 3, a unit a
  cell, drawn square instead of rounded, with the eyes cut out. Its body is at
  full strength, because a 1 px eye is lost in a translucent plane.
- **The set is closed and small**, about thirty. A new noun earns an icon
  only when it gains a place in navigation or a kind badge. Everything else
  is a word.
- **An empty state may carry one tier-one icon** at 32 px in `fg-faint`, above
  its title. This replaces illustration; it is never boxed. (An empty collection
  in Lumi has its tile instead.)
- Tier-one icons are generated from editable source
  (`client/packages/ui/icons`) into `lumilio-ui`. Each
  rigid object in an icon is one group and each real moving part is its own
  path, so that motion can follow the object. The generated files are not
  edited by hand.

#### Icon motion

An icon moves the way the thing it shows moves. The rules were taken from
how Animate UI builds its icons, after a first attempt here moved arbitrary
layers (the dot inside a pin, a head without its body).

1. **Ask what the object does.** If it has a real moving part, that part
   does its real action about its real hinge or track, and holds the pose
   while the pointer rests (a **hold**, 300 ms each way). If it has none, the
   whole object moves once, rigidly, about the point where it is held or
   stands, with a damped overshoot (a **gesture**, 500–800 ms).
2. **Nothing inside a rigid object moves by itself.** The dot stays in the
   pin, the hole stays in the tag, the head moves with the shoulders.
3. **Layers are depth, not separate actors.** Planes that belong to one
   object move together. Planes that are separate objects (the rear and
   front photograph, the lid and the bin) may move against each other.
4. **Small.** At most 2.5 units of travel on the 16-unit grid and 15 degrees
   of rotation. The icon may leave its box while it moves.
5. **If no honest motion exists, the icon does not move.**

| Icon | Kind | Motion |
| --- | --- | --- |
| Assets | hold | the stack spreads: the rear photograph slides out, the front one slides the other way |
| Folders | hold | it opens: the tab rises, the front drops |
| Trash | hold | the lid lifts and tips about its left end |
| Settings | hold | the two knobs slide along their tracks in opposite directions |
| Events | gesture | the two rings hop, the second a beat after the first |
| People | gesture | the figure nods: head and shoulders together, the head a little further |
| Places | gesture | the pin hops and rocks on its tip |
| Albums | gesture | the book tips out about the foot of its spine |
| Tags | gesture | the tag swings from its hole |
| Favourites | gesture | the heart beats once |
| Music | gesture | the note bobs twice, smaller the second time |
| Utilities | gesture | the box is lifted by its handle and set down |

Icon motion starts 90 ms after the pointer arrives, so a pointer sweeping
past moves nothing. It plays for a pointer only: not on keyboard focus, and
on a touch screen a gesture plays on the tap while holds are skipped. Under
reduced motion it does not play.

### Motion

Motion has two jobs. **Feedback** is small and everywhere: it tells the hand
that the interface felt it. **Moments** (section 3) are few and are where
the product is allowed to be remarkable.

| Token | Enter | Exit | Use |
| --- | --- | --- | --- |
| `fast` | 120 ms | 100 ms | hover, press, toggle |
| `base` | 180 ms | 120 ms | menu, popover, tooltip, a state changing colour |
| `slow` | 240 ms | 160 ms | dialog, side panel, viewer, an icon arriving |

Enter with `cubic-bezier(0.2, 0, 0, 1)`, exit with `cubic-bezier(0.4, 0, 1,
1)`, transform and opacity only. Under reduced motion every transition is an
opacity change or nothing.

### Feedback

| When | What moves | Token |
| --- | --- | --- |
| Pointer over a control | its background fades in; the control does not change size or position | `fast` |
| Pointer resting on a navigation entry | its tier-one icon does what that thing does (see Icon motion) | hold or gesture |
| Pressing a button, a tile, a row action | it shrinks by 3% (6% for an icon button) and returns on release | `fast` |
| Toggling a switch or checkbox | the thumb slides; the tick is drawn | `fast` |
| Selecting a thumbnail | it insets and gains the accent ring | `fast` |
| Favouriting | the heart fills and pops once | `slow` |
| Choosing a navigation entry | its tier-one icon and label take their selected colours | `base` |
| A count changing while you watch | the number is replaced with a short vertical slide | `fast` |
| Picking something up to drag | it lifts onto the `overlay` shadow; on drop it settles | `base` |
| A list reordering or an item leaving | neighbours close the gap | `base` |
| Content arriving | it appears; a skeleton does not shimmer | — |
| An error | colour and words; nothing shakes | — |

- Feedback answers something the person just did, or a state that just
  changed in front of them. Pointing counts: the eye is on the icon while
  the pointer rests there, and has left for the page by the time of the
  click. It never plays on its own or to draw attention.
- One thing moves per action: the thing that was touched.
- Every state is readable without the motion. The motion only confirms it.
- Feedback on a control never runs longer than 240 ms. An icon gesture may
  run to 800 ms because nothing waits on it. Nothing repeats, except a
  spinner on a control that is waiting, and Lumi and the island's rim while
  the agent works.

## 5. Shell and navigation

- **Sidebar** (220 px, `bg-sunken`): the mark and name; Assets; then
  *Explore*: Events, People, Subjects (administrators only), Places, Map; then
  *Collections*: Albums, Folders, Tags, Favourites, Pinboard; then Music; then
  at the foot Utilities, Trash, Settings, a one-line system status, and the
  account menu. Rows are 32 px, each with its tier-one icon at 16 px. The active
  row has a 2 px accent bar and `accent-soft` background; in Lumi, its part's
  ground.
- **Top bar** (48 px): breadcrumb on the left; one field in the centre
  (`Ctrl/Cmd+K`), the Search / Agent Island: a search field whose leading
  toggle turns it into Lumi Agent's prompt; Upload and notifications on
  the right. A count badge appears only when the count is above zero. The
  Agent panel has no toggle in the top bar: it opens from the island's
  trace, from the asset viewer, and at `/lumilio`.
- **Page header**: the title in `page` type, optionally one line of facts,
  actions on the right. No icon beside the title; the navigation already
  shows it.
- **Assets is the home page.** There is no dashboard. The system status line
  in the sidebar is the only ambient operational signal; it reads "Up to
  date", "Processing 12 files", or "1 item needs attention" and links to
  Processing. That is the whole Server's work for an administrator; anyone
  else reads how their own files stand, without a link.
- **Administration lives in Settings.** Settings is one area with its own
  left sub-navigation: *Personal* (Account, Appearance), *Media* (Storage,
  Processing, AI, Cloud import), *Server* (Users, Server, About). Storage,
  Processing, AI and Users are visible to administrators only. AI configures
  both AI capabilities, Lumi Agent and the Lumi Intelligence capability switches.
- **A view is not a setting.** Subjects shows the viewer's own collection as
  Lumi understands it; it is a place to look at pictures
  (`/collections/subjects`), named for what is in it. Lumi Intelligence is the
  name of the capabilities. Running Lumi (its switches, what it has
  read on the whole Server, Reindex, its nodes) is Settings → AI.
- **An asset is called an asset.** The system's noun for a managed file is
  Asset (资源), kept in a Repository (资源库); every count and message uses
  it, never "item" or "photo" as a stand-in. Music is the listening view of
  audio assets, with its own nouns (Track, Music Album, Artist, Playlist).
  Asset is added to the terminology registry, and the Chinese sidebar label
  for Assets, today 资源库, becomes 资源 so that it no longer names a
  Repository.
- New navigation labels (Processing, Favourites, Insights) are registered in
  the terminology registry before they ship.
- **The desktop app is a library app, not a service.** Its window is the
  app, and the Server on this computer is how it works. Closing follows each
  platform: on macOS the window hides and the app keeps running, as Photos
  does, and the Dock shows that and brings the window back; on Windows and
  Linux closing quits, unless the Server is shared. Quitting, from any menu,
  key or the Dock, stops this computer's Server first and leaves no process
  behind.
- **The tray belongs to a shared Server.** The tray icon (on macOS, the menu
  bar's) appears only while this computer's Server is shared on the network:
  it says so and where, opens the window and the library in a browser, stops
  sharing, and quits. While the Server is shared, closing the window on
  Windows and Linux leaves the app in the tray, and says so the first time.
  Connected to another Server, the app has no tray.

## 6. Pages

Verdicts: **keep** (the structure is right; restyle to tokens), **rebuild**
(same job, new structure), **merge** (the job moves into another page),
**retire** (removed).

### Library

| Page | Grammar | Verdict | Target |
| --- | --- | --- | --- |
| Assets (`/assets`, also served at `/`) | Table | keep | The model Table. Header: "Assets", count; a three-way visual type switch (All, Photos, Videos) as a segmented control; Sort, Repository scope, Filter (where Audio can still be filtered explicitly, surfaced as a chip), Select as quiet controls. By default the main wall shows photos and videos while audio belongs in Music; Trash, Missing, and Folders still include audio. Scanning a Repository moves to Storage. Search moves to the top bar and the floating search button goes. The toolbar date control opens the year-by-month jump. |
| Search results | Table | rebuild | The same grid as Assets under a row of removable filter chips, with the best-matches row (see Moments) when the query is semantic. Text and semantic search share one field; when the semantic capability is unavailable the field still searches names, tags, and text. |
| Asset viewer | Workbench | rebuild | Solid black. One top bar: close on the left; favourite, share, edit, download, info, more on the right. Info is a 360 px right panel that pushes the image. Previous and next appear at the edges on hover. A filmstrip appears for stacks only. No floating buttons. |
| Home (`/`) | — | retire | Featured photographs become Events. The map becomes Places. Statistics become Insights. Pinned results live on Pinboard. |
| Collections hub | — | retire | The sidebar lists collections directly; a page of rails repeats it. |
| Albums | Table | rebuild | Cover tiles, title and count below. "New album" is the one header action. Detail: typographic header, then the grid. |
| Events | Table | rebuild | Contact sheets (see Moments) titled by date range ("12–14 June 2025"), with the place on the line beneath and the count at its right end; never the word "Event". The detail page opens with the route strip. Detail as Albums. |
| People | Table | rebuild | Circles, name and count below. Detail: a 64 px circle, name, count, then the grid. Unavailable without Person Recognition: one sentence and a link to Processing. |
| Places (`/collections/places`) | Table | rebuild | Cover tiles grouped by reverse-geocoded city/region, title, qualifier, and asset count beneath. Detail: typographic header with "Show on map", then the grid. Unavailable when reverse geocoding is turned off: one sentence and a link to Server settings or Map. |
| Map (`/collections/map`) | Workbench | rebuild | A muted, low-saturation map with photograph clusters on the left; the grid of the visible area in a right panel. Selecting a cluster filters the panel. Place names are human names, never geohashes. Works without reverse geocoding. |
| Folders | Ledger then Table | rebuild | A tree of rows (name, path, count) grouped by Repository. A folder opens as a Table. |
| Tags | Ledger then Table | rebuild | Rows (tag, count), sortable. A tag opens as a Table. |
| Favourites | Table | keep | Assets filtered. |
| Pinboard (`/collections/pinboard`) | Table | rebuild | A responsive grid of pinned Lumi Agent results (frozen snapshots and live views rendered as cover, stat, timeline, or mosaic cards). Opening a card opens its assets in the library (`/assets?pin=...`); removing waits five seconds with Undo. Works even when Lumi Agent is turned off. |
| Trash | Table | rebuild | One sentence states the retention period. "Empty trash" is a quiet destructive control in the header, present only when the trash holds something, confirmed by a dialog that states the count. |
| Utilities | Ledger | rebuild | One group of rows, each a derived view with its count: Duplicates, Documents, Receipts, Illustrations, Edited, Shared links, Insights. No tiles. |
| Duplicates | Workbench | rebuild | One sentence ("14 sets could free 1.2 GB."). Each set is a row of the candidates side by side at equal height with their differing facts beneath; keep one, or dismiss the set. |
| Insights | Ledger | rebuild | Shooting statistics as groups of rows with one straight bar each (focal lengths, bodies and lenses, hours, years). One neutral bar colour. No rings, no heat map. |
| Shared links | Ledger | rebuild | A table: what is shared, link, expiry, state; Copy as the row action, Revoke in the overflow. State filters above the table carry counts. |
| Public share (`/s/:token`) | Table | rebuild | Title, owner, count, Download; then the grid; the mark (Lumi, in its look), small, in the footer. No sidebar, no sign-in prompt. A link with a password asks for it first; an expired or a revoked one says so. |
| Music | Table and Ledger | keep | The structure is right: four tabs, a track table, album tiles, a docked player. Changes are listed under "Music" below. |

### Music

Reviewed with data on 2026-11-30 (albums, artists, tracks, an album, the
player bar). Not reviewed: the expanded player, a playlist, an artist page,
and a track page; their targets follow the rules below and are confirmed when
Phase 6 reaches them.

| Part | Verdict | Target |
| --- | --- | --- |
| Tabs (Playlists, Albums, Artists, Tracks) | keep | `Tabs` under the page header. The top-bar search field searches music while in Music; the page's own search field goes. |
| "Liked tracks" card above the tabs | retire | Liked is the first row of Playlists. |
| Albums | keep | Cover tiles: artwork, 4 px radius, title and artist beneath. Play appears on hover as an `on-media` control. |
| Artists | rebuild | A table (artist, albums, tracks). A local library has no artist photographs, so a grid of circles holds only placeholder icons. |
| Tracks, and the tracks of a playlist | keep | A table: 32 px artwork, title with artist beneath, album, liked, duration. The playing row takes `accent-soft` and `accent-text`; nothing is blue. |
| Playlists | rebuild | A table (name, tracks, total time, updated). "New playlist" is the page action. |
| Music Album page | rebuild | The artwork at 200 px beside a typographic header: the label "Music Album", the title in `page` type, artist, year, one ink Play button. This is the one detail page with a picture in its header, because its list has none. Tracks are a table numbered by track number and grouped by disc, without a thumbnail per row. |
| Player bar | keep | 64 px, docked, full width, reserves its space. Progress is the accent line along its top edge. Controls are plain icons; the volume slider is neutral. |
| Expanded player | rebuild | The Now playing moment: artwork large, a background taken from the artwork with a contrast guard, queue as a table. |

### Tools

| Page | Grammar | Verdict | Target |
| --- | --- | --- | --- |
| Studio | Workbench | rebuild | Entered from a photograph ("Edit"), not from the sidebar. The canvas on `canvas`; tools in a left rail; properties in a right panel; Export in the top bar opens a dialog with presets and a live size estimate. The landing page with tool cards is retired; past edits are the "Edited" view in Utilities. |
| Upload | — | rebuild | Not a page. Dropping files anywhere starts the upload at once to the Repository used last, with Pause and Stop in the tray instead of a confirmation; the top-bar button opens a dialog for choosing the Repository and files deliberately, and so do files the system opens the desktop app with. Progress lives in a tray at the bottom right that survives navigation and holds every running job. Its detailed view is modelled on the Windows file copy dialog: one graph, 72 px high, that is both the progress bar and the speed record. It fills from left to right as the job completes, its height at each point is the throughput at that moment, in the accent while running; a hairline across it marks the speed now, labelled ("131 MB a second"). Beneath it a definition list gives the file being sent, a rounded time left ("about 40 seconds", never a ticking countdown), and what is left to send in files and size; then a line saying how many files were already here and were not sent; then an attention row with Retry only when something failed. Text changes at most twice a second and nothing scrolls. The collapsed view is one line: percent complete, a plain bar, Pause, Stop. Finished, the graph stays in grey as the record of the transfer under a sentence with the count and the elapsed time ("5,000 files uploaded in 58 seconds."). The browser makes no thumbnails. History is in Processing. |
| Lumi Agent | — | rebuild | A right-edge drawer, 400 px, resizable and maximisable, opened from the island and the asset viewer without changing the main view's width. Header: Lumi, "Lumi Agent", state. Results render inline and can be pinned to Pinboard from the island or the panel. When the agent is disabled the panel says so in one sentence with a link to Settings → AI, and the island stays a search field. The dashed board and the large pyramid are retired. Every agent feature has a path without it. |
| Notifications | Ledger | rebuild | A popover of rows (what happened, when, one action), newest first, with "See all" opening Processing. |

### Settings and administration

All Ledger. The current Settings page is the model: keep its two-column
sections and grouped rows, move its tabs to the left sub-navigation, and
replace the coloured icon tiles with tier-one icons where the row is one of
the product's nouns, and with nothing otherwise.

| Section | Verdict | Target |
| --- | --- | --- |
| Account | keep | Profile, then Security rows (Password, Authenticator app, Passkeys) each opening a dialog. |
| Appearance | rebuild | Style (Lumi, Light Table), Theme (Light, Dark, System), Language, Region. Four rows. The theme gallery is retired. |
| AI | keep | A status page. Its sentence says what Lumi has read on the whole Server ("Lumi is reading. 104 of 133 assets are understood."), or that assets wait and no connected node can read them. An attention group names a node that cannot be reached or is incompatible. Lumi Intelligence: one row per capability with how much it has read as a straight bar and its numbers, its switch, which applies at once, and Reindex in the overflow menu. Lumi nodes: each with what it reads and its speed; in the desktop app a last row opens Desktop app, where Lumi on this computer is installed and run. Then Lumi Agent (enablement, provider, model; the first row says what the agent can do and that everything works without it), a draft with its own Save. |
| Storage (`/storage`) | rebuild | Status sentence ("All storage is reachable, with 53.1 GB free."), with the time of the last check as a caption. An attention group when a location is unreachable or a Repository has missing files. Then one group per Storage Location: name, path in monospace beneath it, a capacity bar, and a spec strip of used, free, and total. Its Repositories are a table: name, assets, last scan, a state badge only when not normal, and one contextual action (Scan, Review missing, Reconnect) with the rest in the overflow. Missing and trash counts appear only when above zero and link to their views. "Add Repository" is the page action and stays a four-step dialog. History is an Activity section written as sentences. |
| Processing (`/server-monitor`) | rebuild | Status sentence ("Everything is processed." or "1 file needs attention and 12 are waiting."). An attention group listing each failed or stalled item with its error in plain words, Retry, and Details. Then a Pipeline table: stage; waiting, running, failed as tabular numbers with zeros muted; last activity. Diagnostics is a header action. Indexing and the nodes are in AI. The tray animation, the overview tiles, the grid charts, and the orbit are retired. |
| Subjects (`/collections/subjects`, a sidebar destination; was `/server-monitor?tab=ml` and `?tab=capabilities`) | rebuild | A Workbench, not a Ledger, used like the Map: the map of subjects (see Moments) with a docked 320 px panel, under it on a phone. The panel lists every subject with its cover, the subjects inside it and its count, those a person hid at the end; a chosen one replaces the list with its name, edited in place, the subjects inside it, Open (its wall), an overflow menu (Save as album, Share, Hide) and its assets. No search and no chips: the panel is the index. While assets wait, one sentence at the map's foot counts the viewer's own ("Lumi has read 104 of your 133 assets."). Under about 150 assets there are no subjects: the panel says so and shows the assets. Before anything is read the page is an empty state. What the capabilities have read for everyone, Reindex and the nodes are in Settings, AI. |
| Cloud import | keep | Sources as rows with state and one action. |
| Users | keep | A table (name, role, state, last sign-in); a row opens the detail as today. |
| Server | keep | Grouped rows. The unencrypted-connection notice is an Alert with `fg` text and a warning icon. |
| About | keep | Version, licences, links. |

### Entry

| Page | Verdict | Target |
| --- | --- | --- |
| Sign in, register, MFA, password change | keep | One centred 360 px column on `bg`, no card and no shadow: the mark, the title, the fields, one ink button. In Lumi the mark stands on the tile beside the column. Warnings use the standard Alert with readable text. |
| First-run setup | rebuild | At most five steps with the count visible; account first, storage second, everything else skippable. The final step shows the first photographs arriving. |
| Not found, error | keep | One sentence, one action. |

## 7. What is retired, and why

| Retired | Reason |
| --- | --- |
| The processing tray animation, the capability orbit (replaced by the map of meaning), the grid ("waffle") charts, the overview stat tiles | Rule 4. They decorate numbers that are mostly zero and hide the one thing that needs attention. The tray's idea, work shown as something arriving, lives on in Arriving, where it is made of the real assets. |
| The Home board and its statistics rings | The timeline is the home; a customisable board is a power-user feature few people configure, and the rings encode quantity as angle in four hues. |
| Gradient icon tiles (Utilities, Places, empty collections) | Rule 2. A tile without a photograph carries a single word in a large box. |
| Cover scrims, stacked-paper album covers, hover zoom, 28 px radii | They alter or obscure the photograph. |
| The large pyramid, the pulsing live dot, looping entrance effects | Rule 5. |
| The stock theme gallery | Section 4. |
| Blue and purple in controls and badges | Rule 3. |
| Dashed empty-state boxes with icon tiles | One empty state everywhere: optionally one tier-one icon, a title, one sentence, at most one action, left-aligned in the content column. |
| Coloured icon tiles in Settings rows | Rule 3. Their successor is the tier-one icon: the same presence from layered planes in one colour, with no tile. |

## 8. Building it

- Controls come from `lumilio-ui` (`client/packages/ui`) and nowhere else;
  it is the only importer of `nsh/base` controls. Its `gallery/` sub-app
  shows which primitive serves which job and the states every surface must
  handle.
- A page is assembled from the three grammars' patterns (`TablePage`,
  `LedgerPage` with `Section`, `Group`, `Row`, and `WorkbenchPage`). A page
  does not lay itself out.
- Keep pages thin, keep domain behaviour in the feature, use the query
  lifecycle states of `lumilio-api`, keep copy in `client/locales`, and take
  product terms from [AGENTS.md](../AGENTS.md#rules).

## 9. Before calling a screen done

- It is one grammar, and you can say which.
- Hide the media and Lumi: in Light Table what is left is neutral, with orange
  only on the selected, focused, or active thing. In Lumi, colour is only where
  [Two looks](#two-looks) puts it, and none touches a photograph.
- A status page answers "does anything need me?" in its first sentence.
- Loading, empty, filtered-empty, and error are each designed, and no
  control changes size while it waits.
- Every size, colour, radius, and duration is a token from section 4.
- Nouns carry layered icons in one colour; verbs carry line icons; nothing
  else is an icon. Lumi stands only for Lumi Agent.
- Everything you touched answered, once, and nothing else moved.
- It reads correctly in both looks, in Light and Dark, in English and Chinese, at 1280 px
  and at 390 px.
- Nothing is moving.
