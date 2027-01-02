package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/sidecar"
)

// Studio is the only writer of studio_edits, which says what the Studio records
// on disk do.
type Studio struct{}

// Save lists the record a save has just written, or takes it from the list when
// it holds no edit any more.
func (Studio) Save(e sidecar.StudioEdit, edited bool) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if edited {
			return struct{}{}, put(tx, e)
		}
		return struct{}{}, drop(tx, e.Asset, e.Repository, e.EditedAt.Add(time.Microsecond))
	}
}

// Mirror makes the list of a Repository say what its records do: found are
// those that hold an edit, read since the instant asked. A record saved after
// that stays listed, whatever the read saw; one of an Asset the catalog does not
// have is left out until it does.
func (Studio) Mirror(repository id.ID, asked time.Time, found []sidecar.StudioEdit) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		done := struct{}{}
		keep := make(map[id.ID]bool, len(found))
		for _, e := range found {
			keep[e.Asset] = true
			if err := put(tx, e); err != nil {
				return done, err
			}
		}
		rows, err := studioEditsIn(tx, studioEditsInParams{RepositoryID: repository.String()})
		if err != nil {
			return done, fmt.Errorf("read the Studio edits of %s: %w", repository, err)
		}
		for _, r := range rows {
			a, err := parseID(r.AssetID)
			if err != nil {
				return done, err
			}
			if keep[a] {
				continue
			}
			if err := drop(tx, a, repository, asked); err != nil {
				return done, err
			}
		}
		return done, nil
	}
}

func put(tx db.Tx, e sidecar.StudioEdit) error {
	if err := putStudioEdit(tx, putStudioEditParams{AssetID: e.Asset.String(), RepositoryID: e.Repository.String(), EditedAt: micros(e.EditedAt)}); err != nil {
		return fmt.Errorf("list the Studio edit of %s: %w", e.Asset, err)
	}
	return nil
}

func drop(tx db.Tx, asset, repository id.ID, before time.Time) error {
	if err := dropStudioEdit(tx, dropStudioEditParams{AssetID: asset.String(), RepositoryID: repository.String(), Before: micros(before)}); err != nil {
		return fmt.Errorf("take the Studio edit of %s from the list: %w", asset, err)
	}
	return nil
}

// EditedQuery is a page of the edited Assets; Repository is the zero id for
// every Repository.
type EditedQuery struct {
	Repository    id.ID
	Limit, Offset int64
}

// Edited is an active Asset whose Studio record holds an edit.
type Edited struct {
	Asset            id.ID
	OriginalFilename string
	EditedAt         time.Time
}

// EditedPage is one page, the last edited first, and the count of every one the
// query matches.
type EditedPage struct {
	Assets []Edited
	Total  int64
}

// List reads a page of the edited Assets that the scope sees.
func (Studio) List(sc owner.Scope, qy EditedQuery) db.Read[EditedPage] {
	return func(q db.Query) (EditedPage, error) {
		var page EditedPage
		var user *int64
		if u, one := sc.User(); one {
			v := int64(u)
			user = &v
		} else if !sc.IsEveryone() && !sc.IsSystem() {
			return page, nil
		}
		var repository *string
		if !qy.Repository.IsZero() {
			v := qy.Repository.String()
			repository = &v
		}
		total, err := countStudioEdits(q, countStudioEditsParams{OwnerID: user, RepositoryID: repository})
		if err != nil {
			return page, fmt.Errorf("count edited assets: %w", err)
		}
		page.Total = total.Total
		rows, err := listStudioEdits(q, listStudioEditsParams{OwnerID: user, RepositoryID: repository, Limit: qy.Limit, Offset: qy.Offset})
		if err != nil {
			return page, fmt.Errorf("list edited assets: %w", err)
		}
		for _, r := range rows {
			a, err := parseID(r.AssetID)
			if err != nil {
				return page, err
			}
			page.Assets = append(page.Assets, Edited{Asset: a, OriginalFilename: r.OriginalFilename, EditedAt: instant(r.EditedAt)})
		}
		return page, nil
	}
}
