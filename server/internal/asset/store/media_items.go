package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// MediaItems is the only writer of media_items and media_item_assets
// (DESIGN 5.4, amendment 171): the logical media a user sees, with the
// Assets that are its components. It recomputes the primary in the
// transaction that changes a member's lifecycle; stack and purge call it.
type MediaItems struct{}

// MediaItem is one media_items row.
type MediaItem struct {
	ID         id.ID
	Owner      owner.UserID // 0 when none
	Repository id.ID        // zero when none
	Kind       asset.MediaKind
	Primary    id.ID // zero when none
	GroupKey   string
}

// Component is one media_item_assets row.
type Component struct {
	Asset     id.ID
	Item      id.ID
	Relation  asset.Relation
	Position  int64
	CreatedAt int64
}

// mediaItemRow is the row of every query that reads a media item's columns.
type mediaItemRow = mediaItemByIDRow

func toMediaItem(r mediaItemRow) (MediaItem, error) {
	m := MediaItem{Kind: asset.MediaKind(r.MediaKind)}
	var err error
	if m.ID, err = parseID(r.MediaItemID); err != nil {
		return MediaItem{}, err
	}
	if r.OwnerID != nil {
		m.Owner = owner.UserID(*r.OwnerID)
	}
	if m.Repository, err = optionalID(r.RepositoryID); err != nil {
		return MediaItem{}, err
	}
	if m.Primary, err = optionalID(r.PrimaryAssetID); err != nil {
		return MediaItem{}, err
	}
	if r.GroupKey != nil {
		m.GroupKey = *r.GroupKey
	}
	return m, nil
}

// ByID reads a media item; ErrNotFound when there is none.
func (MediaItems) ByID(q db.Query, mid id.ID) (MediaItem, error) {
	r, err := mediaItemByID(q, mediaItemByIDParams{MediaItemID: mid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return MediaItem{}, ErrNotFound
	}
	if err != nil {
		return MediaItem{}, err
	}
	return toMediaItem(r)
}

// ForAsset reads the media item an Asset is a component of; ok is false when
// it is a component of none.
func (MediaItems) ForAsset(q db.Query, aid id.ID) (MediaItem, bool, error) {
	r, err := mediaItemForAsset(q, mediaItemForAssetParams{AssetID: aid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return MediaItem{}, false, nil
	}
	if err != nil {
		return MediaItem{}, false, err
	}
	m, err := toMediaItem(mediaItemRow(r))
	return m, err == nil, err
}

// Components lists the components of a media item in the order the primary is
// picked by.
func (MediaItems) Components(q db.Query, mid id.ID) ([]Component, error) {
	rows, err := mediaItemComponents(q, mediaItemComponentsParams{MediaItemID: mid.String()})
	if err != nil {
		return nil, err
	}
	var out []Component
	for _, r := range rows {
		c := Component{Relation: asset.Relation(r.Relation), Position: r.Position, CreatedAt: r.CreatedAt}
		if c.Asset, err = parseID(r.AssetID); err != nil {
			return nil, err
		}
		if c.Item, err = parseID(r.MediaItemID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// create makes the media item of an Asset the first time it is bound to a
// present entry, with the Asset as primary and as its "original" component
// (legacy: CreateMediaItemForAsset, AttachAssetToMediaItem). at is the
// instant of both rows: Bind's (amendment 541).
func (MediaItems) create(tx db.Tx, aid id.ID, user owner.UserID, repository id.ID, kind asset.MediaKind, at db.Time) (id.ID, error) {
	mid := tx.NewID()
	own, primary := int64(user), aid.String()
	if err := insertMediaItem(tx, insertMediaItemParams{
		MediaItemID: mid.String(), OwnerID: &own, RepositoryID: optional(repository), MediaKind: string(kind),
		PrimaryAssetID: &primary, CreatedAt: at,
	}); err != nil {
		return id.ID{}, fmt.Errorf("create media item: %w", err)
	}
	if err := insertOriginalComponent(tx, insertOriginalComponentParams{AssetID: aid.String(), MediaItemID: mid.String(), CreatedAt: at}); err != nil {
		return id.ID{}, fmt.Errorf("attach component: %w", err)
	}
	return mid, nil
}

// Attach makes an Asset a component of a media item, moving it out of the
// one it was in; the old item is dissolved when it has no component left and
// re-picks its primary otherwise. The new item re-picks too.
func (m MediaItems) Attach(tx db.Tx, mid, aid id.ID, rel asset.Relation, position int64) error {
	if !rel.Valid() {
		return fmt.Errorf("%w: relation %q", ErrInvalid, rel)
	}
	prev, had, err := m.ForAsset(tx, aid)
	if err != nil {
		return err
	}
	if had && prev.ID == mid {
		return updateComponent(tx, updateComponentParams{AssetID: aid.String(), Relation: string(rel), Position: position})
	}
	if had {
		if err := deleteComponent(tx, deleteComponentParams{AssetID: aid.String()}); err != nil {
			return fmt.Errorf("detach component: %w", err)
		}
	}
	if err := insertComponent(tx, insertComponentParams{
		AssetID: aid.String(), MediaItemID: mid.String(), Relation: string(rel), Position: position, CreatedAt: db.TimeOf(tx.Now()),
	}); err != nil {
		return fmt.Errorf("attach component: %w", err)
	}
	if had {
		if err := m.settle(tx, prev.ID); err != nil {
			return err
		}
	}
	return m.settle(tx, mid)
}

// Detach removes an Asset from its media item; the item is dissolved when it
// has no component left, and otherwise re-picks its primary.
func (m MediaItems) Detach(tx db.Tx, aid id.ID) error {
	prev, had, err := m.ForAsset(tx, aid)
	if err != nil || !had {
		return err
	}
	if err := deleteComponent(tx, deleteComponentParams{AssetID: aid.String()}); err != nil {
		return fmt.Errorf("detach component: %w", err)
	}
	return m.settle(tx, prev.ID)
}

// SetRelation changes the relation of a component (stack and live-photo
// matching assign relations).
func (MediaItems) SetRelation(tx db.Tx, aid id.ID, rel asset.Relation) error {
	if !rel.Valid() {
		return fmt.Errorf("%w: relation %q", ErrInvalid, rel)
	}
	res, err := setComponentRelation(tx, setComponentRelationParams{AssetID: aid.String(), Relation: string(rel)})
	return touched(res, err, "set relation")
}

// ReconcileRelation sets the relation a metadata read confirmed, unless the
// relation was assigned by stack or live-photo matching or already is that
// (legacy: ReconcileMediaItemComponentRelation), so a retry is idempotent.
func (MediaItems) ReconcileRelation(tx db.Tx, aid id.ID, rel asset.Relation) error {
	if !rel.Valid() {
		return fmt.Errorf("%w: relation %q", ErrInvalid, rel)
	}
	if err := reconcileComponentRelation(tx, reconcileComponentRelationParams{AssetID: aid.String(), Relation: string(rel)}); err != nil {
		return fmt.Errorf("reconcile relation: %w", err)
	}
	return nil
}

// SetKind changes the kind of a media item.
func (MediaItems) SetKind(tx db.Tx, mid id.ID, kind asset.MediaKind) error {
	if !kind.Valid() {
		return fmt.Errorf("%w: media kind %q", ErrInvalid, kind)
	}
	res, err := setMediaItemKind(tx, setMediaItemKindParams{MediaItemID: mid.String(), MediaKind: string(kind), UpdatedAt: db.TimeOf(tx.Now())})
	return touched(res, err, "set media kind")
}

// Repick recomputes the primary of a media item from its components.
func (m MediaItems) Repick(tx db.Tx, mid id.ID) error { return m.settle(tx, mid) }

// settle dissolves an item with no component and otherwise re-picks the
// primary: the best active component, and when none is active the best one
// when the primary is gone (legacy: lifecycle/purge.go).
func (MediaItems) settle(tx db.Tx, mid id.ID) error {
	members, err := members(tx, mid)
	if err != nil {
		return err
	}
	if len(members) == 0 {
		if err := deleteMediaItem(tx, deleteMediaItemParams{MediaItemID: mid.String()}); err != nil {
			return fmt.Errorf("dissolve media item: %w", err)
		}
		return nil
	}
	current, err := mediaItemPrimary(tx, mediaItemPrimaryParams{MediaItemID: mid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	cur := ""
	if current.PrimaryAssetID != nil {
		cur = *current.PrimaryAssetID
	}
	inItem := false
	for _, m := range members {
		inItem = inItem || m.AssetID == cur
	}
	next := asset.PickPrimary(members, cur)
	if !inItem && next == cur {
		// The primary left the item and no component is active: the best
		// component, an active one first, serves (legacy purge re-pick).
		next, _ = asset.RepickPrimary(members)
	}
	return setPrimary(tx, mid, cur, next)
}

func setPrimary(tx db.Tx, mid id.ID, cur, next string) error {
	if next == cur || next == "" {
		return nil
	}
	if err := setMediaItemPrimary(tx, setMediaItemPrimaryParams{MediaItemID: mid.String(), PrimaryAssetID: &next, UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
		return fmt.Errorf("set primary: %w", err)
	}
	return nil
}

// repickAfterLifecycle is the media-item half of the old trigger
// asset_lifecycle_state_changed: the item the Asset belongs to re-picks its
// primary among the active components, and keeps it when none is active.
func (MediaItems) repickAfterLifecycle(tx db.Tx, aid id.ID) error {
	item, err := mediaItemOfAsset(tx, mediaItemOfAssetParams{AssetID: aid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	mid := item.MediaItemID
	ms, err := members(tx, mustID(mid))
	if err != nil {
		return err
	}
	current, err := mediaItemPrimary(tx, mediaItemPrimaryParams{MediaItemID: mid})
	if err != nil {
		return err
	}
	cur := ""
	if current.PrimaryAssetID != nil {
		cur = *current.PrimaryAssetID
	}
	return setPrimary(tx, mustID(mid), cur, asset.PickPrimary(ms, cur))
}

func mustID(s string) id.ID {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}
	}
	return v
}

func members(q db.Query, mid id.ID) ([]asset.Member, error) {
	rows, err := mediaItemMembers(q, mediaItemMembersParams{MediaItemID: mid.String()})
	if err != nil {
		return nil, err
	}
	var out []asset.Member
	for _, r := range rows {
		out = append(out, asset.Member{
			AssetID: r.AssetID, Relation: asset.Relation(r.Relation), Position: r.Position, CreatedAt: r.CreatedAt,
			Lifecycle: asset.LifecycleState(r.LifecycleState),
		})
	}
	return out, nil
}

// RehomeMediaItems gives every media item of a Repository that has a
// component with a present file in another Repository to that Repository,
// before the Repository is removed (legacy: storage/repo_manager.go
// 1053-1083). It is the first step of the removal; the stack rehome reads
// what it left. It returns how many items moved.
func (MediaItems) RehomeMediaItems(tx db.Tx, repository id.ID) (int64, error) {
	n, err := rehomeMediaItems(tx, rehomeMediaItemsParams{RepositoryID: repository.String()})
	if err != nil {
		return 0, fmt.Errorf("rehome repository media items: %w", err)
	}
	return n, nil
}
