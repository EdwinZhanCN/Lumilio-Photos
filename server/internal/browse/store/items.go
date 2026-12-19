package store

import (
	"fmt"

	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	sharestore "lumilio.dev/server/internal/share/store"
)

// Browse reads the browse unit's lists and collections.
type Browse struct{}

// Items is one page of the gallery with its counts, in one snapshot. Expanded
// mode lists one row per media item; collapsed mode groups stacked items into
// one row per stack, at the place of its cover (legacy: QueryBrowseItems). The
// asset set limits the media items to those with a component in it; nil is no
// limit. The invalid scope sees an empty page.
func (Browse) Items(sc owner.Scope, p browse.Params, assets []id.ID) db.Read[ItemsPage] {
	return func(q db.Query) (ItemsPage, error) {
		values, ok := filterValues(sc, p, assets)
		if !ok {
			return ItemsPage{Items: []Item{}}, nil
		}
		return pageOf(q, values, p.StackMode)
	}
}

// Shared is one page of a public share's snapshot (legacy: public.go:144-150,
// QueryBrowseItems over the share's AssetSetSource with no owner; DESIGN 6.3
// "Token access", amendment 478): the media items with a component among
// g.Link().AssetIDs, whatever their owner. The parameters are fixed: filename
// search, date_captured, expanded, every filter absent; owner_id is bound NULL
// by the value builder Items shares, and no owner.Scope is made. A zero grant
// or a link with no Asset ids is the empty page with no statement (an empty set
// is no limit to the browse statement).
func (Browse) Shared(g sharestore.Grant, limit, offset int) db.Read[ItemsPage] {
	return func(q db.Query) (ItemsPage, error) {
		link := g.Link()
		if link.ID.IsZero() || len(link.AssetIDs) == 0 {
			return ItemsPage{Items: []Item{}}, nil
		}
		p := browse.Params{SearchType: browse.SearchFilename, SortBy: browse.SortDateCaptured, StackMode: browse.StackExpanded, Limit: limit, Offset: offset}
		return pageOf(q, valueMap(nil, p, link.AssetIDs), p.StackMode)
	}
}

// pageOf reads the counts and the page of one bound eligible set.
func pageOf(q db.Query, values map[string]any, stackMode string) (ItemsPage, error) {
	var page ItemsPage
	if err := count(q, countItemsSQL, values, &page.TotalMediaItems); err != nil {
		return ItemsPage{}, fmt.Errorf("failed to count media items: %w", err)
	}
	if err := count(q, countFilesSQL, values, &page.TotalFiles); err != nil {
		return ItemsPage{}, fmt.Errorf("failed to count media item files: %w", err)
	}
	if stackMode == browse.StackExpanded {
		items, err := expanded(q, values)
		if err != nil {
			return ItemsPage{}, err
		}
		media := make([]Item, 0, len(items))
		for i := range items {
			media = append(media, Item{Media: &items[i]})
		}
		page.Items, page.TotalVisible = media, page.TotalMediaItems
		return page, nil
	}
	if err := count(q, countCollapsedSQL, values, &page.TotalVisible); err != nil {
		return ItemsPage{}, fmt.Errorf("failed to count collapsed browse items: %w", err)
	}
	items, err := collapsed(q, values)
	if err != nil {
		return ItemsPage{}, err
	}
	page.Items = items
	return page, nil
}

// Media lists the media items the filters let through, one row each with no
// collapse, newest first, with their primary Assets and no count: the
// candidates of the featured photos (legacy: QueryAssets).
func (Browse) Media(sc owner.Scope, p browse.Params) db.Read[[]MediaItem] {
	return func(q db.Query) ([]MediaItem, error) {
		values, ok := filterValues(sc, p, nil)
		if !ok {
			return []MediaItem{}, nil
		}
		return expanded(q, values)
	}
}

// Timeline is the ordering instant of every visible row in gallery order, for
// the monthly buckets: the rows of the expanded list, or of the collapsed one
// (legacy: catalog.QueryTimelineTimestamps).
func (Browse) Timeline(sc owner.Scope, p browse.Params, assets []id.ID) db.Read[[]browse.TimelineRow] {
	return func(q db.Query) ([]browse.TimelineRow, error) {
		values, ok := filterValues(sc, p, assets)
		if !ok {
			return []browse.TimelineRow{}, nil
		}
		text := timelineCollapsedSQL
		if p.StackMode == browse.StackExpanded {
			text = timelineExpandedSQL
		}
		stmt, args, err := compile(text, values)
		if err != nil {
			return nil, err
		}
		rows := q.Rows(stmt, args...)
		defer func() { _ = rows.Close() }()
		out := make([]browse.TimelineRow, 0, 256)
		for rows.Next() {
			var r browse.TimelineRow
			if err := rows.Scan(&r.SortMicros, &r.CaptureOffsetMinutes); err != nil {
				return nil, fmt.Errorf("query timeline timestamps: %w", err)
			}
			out = append(out, r)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("query timeline timestamps: %w", err)
		}
		return out, nil
	}
}

func count(q db.Query, text string, values map[string]any, dest *int64) error {
	stmt, args, err := compile(text, values)
	if err != nil {
		return err
	}
	return q.Row(stmt, args...).Scan(dest)
}

func expanded(q db.Query, values map[string]any) ([]MediaItem, error) {
	stmt, args, err := compile(expandedSQL, values)
	if err != nil {
		return nil, err
	}
	rows := q.Rows(stmt, args...)
	defer func() { _ = rows.Close() }()
	out := []MediaItem{}
	for rows.Next() {
		var (
			m                 MediaItem
			stackID, stackKnd *string
			raw, jpeg, edited int64
			live              int64
		)
		a, err := scanAssetWith(rows, &m.ID, &m.Kind, &m.ComponentCount, &raw, &jpeg, &edited, &live, &stackID, &stackKnd)
		if err != nil {
			return nil, fmt.Errorf("list media items: %w", err)
		}
		m.Primary = a
		m.HasRAW, m.HasJPEG, m.HasEdited, m.HasLiveMotion = raw != 0, jpeg != 0, edited != 0, live != 0
		if stackID != nil {
			if m.Stack, err = parseID(*stackID); err != nil {
				return nil, err
			}
		}
		if stackKnd != nil {
			m.StackKind = *stackKnd
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list media items: %w", err)
	}
	return out, nil
}

func collapsed(q db.Query, values map[string]any) ([]Item, error) {
	stmt, args, err := compile(collapsedSQL, values)
	if err != nil {
		return nil, err
	}
	rows := q.Rows(stmt, args...)
	defer func() { _ = rows.Close() }()
	out := []Item{}
	for rows.Next() {
		var (
			kind              string
			stackID, stackKnd *string
			member, matched   *string
			cover             MediaItem
			raw, jpeg, edited int64
			live              int64
		)
		a, err := scanAssetWith(rows, &kind, &stackID, &stackKnd, &cover.ID, &cover.Kind, &cover.ComponentCount, &raw, &jpeg, &edited, &live, &member, &matched)
		if err != nil {
			return nil, fmt.Errorf("list collapsed browse items: %w", err)
		}
		cover.Primary = a
		cover.HasRAW, cover.HasJPEG, cover.HasEdited, cover.HasLiveMotion = raw != 0, jpeg != 0, edited != 0, live != 0
		if kind != "stack" {
			out = append(out, Item{Media: &cover})
			continue
		}
		if stackID == nil {
			return nil, fmt.Errorf("collapsed browse row missing stack id for media item %s", cover.ID)
		}
		s := &Stack{Cover: cover}
		if s.ID, err = parseID(*stackID); err != nil {
			return nil, err
		}
		if stackKnd != nil {
			s.Kind = *stackKnd
		}
		s.Cover.Stack, s.Cover.StackKind = s.ID, s.Kind
		if s.Members, err = decodeMembers(member); err != nil {
			return nil, fmt.Errorf("decode stack members for %s: %w", s.ID, err)
		}
		if s.Matched, err = decodeMembers(matched); err != nil {
			return nil, fmt.Errorf("decode matched stack members for %s: %w", s.ID, err)
		}
		out = append(out, Item{Stack: s})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list collapsed browse items: %w", err)
	}
	return out, nil
}
