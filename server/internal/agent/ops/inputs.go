package ops

// The tool inputs, as the model sees them: their JSON schemas are inferred from
// these fields and tags, so a tag is part of the contract the recorded model
// requests carry (legacy: agent/tools/*.go input types, core/music.go
// MusicSearch). A description tag stops at its first comma, as it always did.

type AddToAlbumInput struct {
	RefID   string `json:"ref_id" jsonschema:"description=Ref of the assets to add"`
	AlbumID int    `json:"album_id" jsonschema:"description=Target album id"`
}

type AssetFilterInput struct {
	DateFrom             string   `json:"date_from,omitempty" jsonschema:"description=Start date in YYYY-MM-DD format"`
	DateTo               string   `json:"date_to,omitempty" jsonschema:"description=End date in YYYY-MM-DD format"`
	Type                 string   `json:"type,omitempty" jsonschema:"enum=PHOTO,enum=VIDEO,enum=AUDIO,description=Asset type"`
	Filename             string   `json:"filename,omitempty" jsonschema:"description=Filename substring to search for"`
	Composition          string   `json:"composition,omitempty" jsonschema:"enum=contains_raw,enum=jpeg_raw,enum=raw_unpaired,enum=no_raw,enum=live_photo,description=Filter media items by component composition (e.g. jpeg_raw for JPEG+RAW pairs)"`
	StackMembership      string   `json:"stack_membership,omitempty" jsonschema:"enum=stacked,enum=unstacked,description=Filter media items by presentation-stack membership"`
	StackKinds           []string `json:"stack_kinds,omitempty" jsonschema:"description=Stack kinds to filter by (burst, manual); implies stacked membership"`
	Rating               *int     `json:"rating,omitempty" jsonschema:"description=Filter by exact rating (0-5)"`
	Liked                *bool    `json:"liked,omitempty" jsonschema:"description=Filter for liked/favorited assets"`
	Place                string   `json:"place,omitempty" jsonschema:"description=Place name to match against the library's location clusters (e.g. Kyoto, Tokyo Tower)"`
	Camera               string   `json:"camera,omitempty" jsonschema:"description=Camera model substring (e.g. Nikon Z8)"`
	Lens                 string   `json:"lens,omitempty" jsonschema:"description=Lens model substring"`
	AlbumID              *int     `json:"album_id,omitempty" jsonschema:"description=Filter to assets in this album id"`
	EventID              string   `json:"event_id,omitempty" jsonschema:"description=Stable Event UUID returned by lookup_events"`
	TagNames             []string `json:"tag_names,omitempty" jsonschema:"description=Tag names to filter by (AND semantics — assets must have all listed tags)"`
	MinQualityPercentile *float64 `json:"min_quality_percentile,omitempty" jsonschema:"description=Keep only assets whose SigLIP aesthetic score is at/above this percentile (1-99) of the matched set's scored assets — e.g. 75 keeps the top quartile. Unscored assets are dropped."`
}

type BulkLikeInput struct {
	RefID string `json:"ref_id" jsonschema:"description=Ref of the asset set to like/unlike"`
	Liked bool   `json:"liked" jsonschema:"description=true to like, false to unlike"`
}

type CombineInput struct {
	Op   string   `json:"op" jsonschema:"enum=union,enum=intersect,enum=diff,description=Set operation. diff = first ref minus all others"`
	Refs []string `json:"refs" jsonschema:"description=Two or more ref ids. Order matters: the first ref's ordering is kept"`
}

type CreateAlbumInput struct {
	RefID string `json:"ref_id" jsonschema:"description=Ref of the assets to put in the album"`
	Title string `json:"title" jsonschema:"description=Album title, in the user's language"`
}

type DedupeInput struct {
	RefID          string `json:"ref_id" jsonschema:"description=Ref to collapse near-duplicates in"`
	KeepPerCluster int    `json:"keep_per_cluster,omitempty" jsonschema:"description=How many frames to keep per near-duplicate/burst cluster (default 1; use 2-3 when the user wants a few best frames per burst)"`
}

type DescribeInput struct {
	RefID string `json:"ref_id" jsonschema:"description=Ref to summarize"`
}

type InspectInput struct {
	RefID string `json:"ref_id" jsonschema:"description=Ref to inspect (max 3 assets)"`
}

type LookupPeopleInput struct {
	NameQuery string `json:"name_query,omitempty" jsonschema:"description=Partial or full person name; empty lists the most photographed people"`
}

type LookupAlbumsInput struct {
	TitleQuery string `json:"title_query,omitempty" jsonschema:"description=Partial or full album title; empty lists the largest albums"`
}

type LookupEventsInput struct {
	TitleQuery string `json:"title_query,omitempty" jsonschema:"description=Partial Event title; empty lists recent Events"`
}

type SaveMusicPlaylistInput struct {
	RefID        string `json:"ref_id"`
	Title        string `json:"title,omitempty" jsonschema:"description=New playlist title; omit when appending"`
	PlaylistID   string `json:"playlist_id,omitempty" jsonschema:"description=Existing owned playlist ID from lookup_music_playlists; omit to create"`
	SkipExisting bool   `json:"skip_existing" jsonschema:"description=When appending, skip tracks already present only when the user requests deduplication"`
}

type PeekInput struct {
	RefID string `json:"ref_id" jsonschema:"description=Ref to peek into"`
	N     int    `json:"n,omitempty" jsonschema:"description=How many rows (default 5, max 10)"`
}

type SearchSemanticInput struct {
	Query      string `json:"query" jsonschema:"description=What the photos should depict, e.g. 'sunset over the sea'"`
	Strictness string `json:"strictness,omitempty" jsonschema:"enum=loose,enum=normal,enum=strict,description=Relevance bar. Default normal. Only use strict when a previous receipt reported the snapshot cap was hit, or the user explicitly insists on the most exhaustive precise matching — it runs an expensive exact scan"`
}

type SearchTextInput struct {
	Query string `json:"query" jsonschema:"description=Text to find inside photos (signs, documents, screenshots)"`
}

type SearchPeopleInput struct {
	PersonIDs []int `json:"person_ids" jsonschema:"description=Person ids from lookup_people. Union semantics: assets with ANY of these people; intersect refs for 'both people'"`
}

type ReadOCRInput struct {
	RefID string `json:"ref_id" jsonschema:"description=Ref to read stored OCR Text Recognition content from (max 2 assets)"`
}

type ShowInput struct {
	RefID  string `json:"ref_id" jsonschema:"description=Ref of the asset set to display,required"`
	Title  string `json:"title,omitempty" jsonschema:"description=Optional title for the widget"`
	Widget string `json:"widget,omitempty" jsonschema:"description=Initial view to render (the user can switch it on the board),enum=cover_card,enum=number_card,enum=spark_card,enum=mosaic_card,default=cover_card"`
}

type TagAssetsInput struct {
	RefID string   `json:"ref_id" jsonschema:"description=Ref of the asset set to tag/untag,required"`
	Tags  []string `json:"tags" jsonschema:"description=Tag names to add or remove,minItems=1,maxItems=32"`
	Mode  string   `json:"mode" jsonschema:"enum=add,enum=remove,default=add"`
}

type RankInput struct {
	RefID string `json:"ref_id" jsonschema:"description=Ref to reorder"`
	By    string `json:"by" jsonschema:"enum=time,enum=quality,enum=relevance,description=Ranking dimension"`
	Desc  *bool  `json:"desc,omitempty" jsonschema:"description=Descending order (default true: newest/best first)"`
}

type TopInput struct {
	RefID string `json:"ref_id" jsonschema:"description=Ref to take from"`
	N     int    `json:"n" jsonschema:"description=How many members to keep from the front"`
}

type SampleInput struct {
	RefID    string `json:"ref_id" jsonschema:"description=Ref to sample from"`
	N        int    `json:"n" jsonschema:"description=Sample size"`
	Strategy string `json:"strategy,omitempty" jsonschema:"enum=random,enum=spread_over_time,description=random (default) or spread_over_time for an even chronological spread"`
}

type MusicSearch struct {
	RefID                 string  `json:"ref_id,omitempty" jsonschema:"description=Optional existing selection ref to refine; always use the latest attached selection when refining"`
	Query                 string  `json:"query,omitempty"`
	Artist                string  `json:"artist,omitempty"`
	ExcludeArtist         string  `json:"exclude_artist,omitempty"`
	Genre                 string  `json:"genre,omitempty"`
	LikedOnly             bool    `json:"liked_only,omitempty"`
	MinRating             int     `json:"min_rating,omitempty" jsonschema:"minimum=0,maximum=5"`
	MissingCover          bool    `json:"missing_cover,omitempty"`
	MissingLyrics         bool    `json:"missing_lyrics,omitempty"`
	DurationBudgetSeconds float64 `json:"duration_budget_seconds,omitempty" jsonschema:"description=Maximum total duration; excludes tracks with unknown duration"`
	DiverseArtists        bool    `json:"diverse_artists,omitempty" jsonschema:"description=Round-robin artist ordering before selection"`
	Limit                 int     `json:"limit,omitempty" jsonschema:"minimum=1,maximum=100"`
}
