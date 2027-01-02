package http

import (
	"encoding/json"
	"strings"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	browseops "lumilio.dev/server/internal/browse/ops"
	browsestore "lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/owner"
)

// A person's Assets are the gallery's list with the person filter (legacy:
// api/people/people.go:344-363, assetquery.Build, ScopeToOwner and
// BrowseResponse). The answer is the gallery's own; its converters are that
// unit's, so they are written here again, as agent-svc's pin list does.

// assetScope is the old ScopeToOwner (legacy: api/assetquery/browse.go:59-69)
// for p, the signed-in caller RequirePrincipal answered (amendments 564, 567):
// the caller's own Assets when the trimmed filter names an Event, an
// administrator's included; else p.Scope(), the scope the gate put in the
// ReadScope (one user's for a user, everyone's for an administrator). It takes
// the Principal, not the Call, so it cannot be reached with nobody.
func assetScope(p httpapi.Principal, f dto.AssetFilterDTO) owner.Scope {
	if f.EventID != nil && strings.TrimSpace(*f.EventID) != "" {
		return owner.Of(p.User)
	}
	return p.Scope()
}

// listResponse is the old BrowseResponse (legacy: api/assetquery/browse.go).
func listResponse(res browseops.ListResult, limit, offset int) dto.QueryAssetsResponseDTO {
	visible, mediaItems, files := int(res.Page.TotalVisible), int(res.Page.TotalMediaItems), int(res.Page.TotalFiles)
	return dto.QueryAssetsResponseDTO{
		Items: browseItems(res.Page.Items), TotalVisible: &visible, TotalMediaItems: &mediaItems, TotalFiles: &files,
		StackMode: res.StackMode, Limit: limit, Offset: offset,
	}
}

// browseItems converts the gallery's rows: a collapsed stack with its cover
// and members, or one media item; a row with neither is dropped.
func browseItems(items []browsestore.Item) httpapi.List[dto.BrowseItemDTO] {
	out := make(httpapi.List[dto.BrowseItemDTO], 0, len(items))
	for _, it := range items {
		switch {
		case it.Stack != nil:
			s := it.Stack
			cover := mediaItem(s.Cover)
			size := len(s.Members)
			cover.Stack = &dto.StackPreviewDTO{StackID: s.ID.String(), StackKind: s.Kind, StackCover: true, StackSize: &size}
			out = append(out, dto.BrowseItemDTO{
				Type: "stack", ID: "stack:" + s.ID.String(),
				Stack: &dto.BrowseStackDTO{StackID: s.ID.String(), StackKind: s.Kind, Cover: cover, Members: stackMembers(s.Members), MatchedMembers: stackMembers(s.Matched)},
			})
		case it.Media != nil:
			m := mediaItem(*it.Media)
			out = append(out, dto.BrowseItemDTO{Type: "media_item", ID: "media:" + it.Media.ID.String(), MediaItem: &m})
		}
	}
	return out
}

func stackMembers(ms []browsestore.StackMember) httpapi.List[dto.BrowseStackMemberDTO] {
	out := make(httpapi.List[dto.BrowseStackMemberDTO], 0, len(ms))
	for _, m := range ms {
		out = append(out, dto.BrowseStackMemberDTO{MediaItemID: m.MediaItem.String(), PrimaryAssetID: m.PrimaryAsset.String()})
	}
	return out
}

func mediaItem(m browsestore.MediaItem) dto.BrowseMediaItemDTO {
	d := dto.BrowseMediaItemDTO{
		MediaItemID: m.ID.String(), MediaKind: m.Kind, PrimaryAsset: galleryAsset(m.Primary),
		Composition: dto.MediaCompositionDTO{ComponentCount: int(m.ComponentCount), HasRAW: m.HasRAW, HasJPEG: m.HasJPEG, HasEdited: m.HasEdited, HasLiveMotion: m.HasLiveMotion},
	}
	if !m.Stack.IsZero() {
		d.Stack = &dto.StackPreviewDTO{StackID: m.Stack.String(), StackKind: m.StackKind}
	}
	return d
}

// galleryAsset is the old ToAssetDTO (legacy: api/assetquery/types.go:106-154).
func galleryAsset(a assetstore.Asset) dto.AssetDTO {
	ownerID := int32(a.Owner)
	d := dto.AssetDTO{
		AssetID: a.ID.String(), OwnerID: &ownerID, ContentID: a.ContentID.String(), Type: string(a.Type),
		OriginalFilename: a.OriginalFilename, MimeType: a.MimeType, Width: narrow32(a.Width), Height: narrow32(a.Height), Duration: a.Duration,
		UploadTime: a.UploadTime.UTC(), GPSLatitude: a.GPSLatitude, GPSLongitude: a.GPSLongitude, Rating: narrow32(a.Rating),
		LifecycleState: string(a.Lifecycle), Status: dto.AssetStatusDTO{State: processingState(a.Status)},
		Colors: dto.ColorsOf(a.Colors),
	}
	if a.TakenTime != nil {
		t := a.TakenTime.UTC()
		d.TakenTime = &t
	}
	if a.CaptureOffsetMinutes != nil {
		v := int16(*a.CaptureOffsetMinutes)
		d.CaptureOffsetMinutes = &v
	}
	liked := a.Liked
	d.Liked = &liked
	if a.SpecificMetadata != "" {
		d.Metadata = json.RawMessage(a.SpecificMetadata)
	}
	return d
}

// processingState reads the catalog's status column as the gallery does: a
// value that is not one of the three states counts as processing.
func processingState(raw string) string {
	var stored struct {
		State string `json:"state"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &stored) != nil {
		return "processing"
	}
	switch stored.State {
	case "completed", "failed", "processing":
		return stored.State
	}
	return "processing"
}

func widen[T ~int | ~int32](v *T) *int64 {
	if v == nil {
		return nil
	}
	n := int64(*v)
	return &n
}

// galleryFilter is the model's form of the decoded filter, as the gallery's.
func galleryFilter(f dto.AssetFilterDTO) browse.Filter {
	out := browse.Filter{
		RepositoryID: f.RepositoryID, EventID: f.EventID, AlbumID: widen(f.AlbumID), Type: f.Type, Types: f.Types,
		OwnerID: widen(f.OwnerID), Rating: widen(f.Rating), Liked: f.Liked, LifecycleState: f.LifecycleState,
		CameraModel: f.CameraModel, Lens: f.Lens, PlaceKey: f.PlaceKey, RegionID: f.RegionID, TagName: f.TagName, TagSource: f.TagSource,
		TagNames: f.TagNames, PersonID: widen(f.PersonID), FolderPath: f.FolderPath, FolderRecursive: f.FolderRecursive,
	}
	if f.MediaItem != nil {
		out.Composition = f.MediaItem.Composition
	}
	if f.Stack != nil {
		out.StackMembership, out.StackKinds = f.Stack.Membership, f.Stack.Kinds
	}
	if f.Filename != nil {
		out.Filename = &browse.Filename{Value: f.Filename.Value, Operator: f.Filename.Operator}
	}
	if f.Date != nil {
		out.Date = &browse.DateRange{From: f.Date.From, To: f.Date.To, FromDateOnly: f.Date.FromDateOnly, ToDateOnly: f.Date.ToDateOnly}
	}
	if f.Location != nil {
		out.Location = &browse.BBox{North: f.Location.North, South: f.Location.South, East: f.Location.East, West: f.Location.West}
	}
	return out
}

func narrow32(v *int64) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}
