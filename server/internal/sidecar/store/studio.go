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

// Save records what a save has just written, whatever was listed: whether the
// record holds an edit, and when it was saved.
func (Studio) Save(e sidecar.StudioEdit, edited bool) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		return struct{}{}, write(tx, e, edited)
	}
}

func write(tx db.Tx, e sidecar.StudioEdit, edited bool) error {
	var is int64
	if edited {
		is = 1
	}
	if err := saveStudioEdit(tx, saveStudioEditParams{
		AssetID: e.Asset.String(), RepositoryID: e.Repository.String(), Edited: is, EditedAt: micros(e.EditedAt), Now: micros(tx.Now()),
	}); err != nil {
		return fmt.Errorf("list the Studio edit of %s: %w", e.Asset, err)
	}
	return nil
}

// Found is what a read of a Repository's Studio records gave.
type Found struct {
	// Asked is when the read began: a row written since is newer than the read.
	Asked time.Time
	// Edits are the records that hold an edit, and Unread the Assets whose
	// record could not be read, which keep their row.
	Edits  []sidecar.StudioEdit
	Unread []id.ID
}

// Mirror makes the rows of a Repository say what its records do. A record of an
// Asset the catalog does not have is left out until it does.
func (Studio) Mirror(repository id.ID, f Found) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		done := struct{}{}
		keep := make(map[id.ID]bool, len(f.Edits)+len(f.Unread))
		for _, a := range f.Unread {
			keep[a] = true
		}
		for _, e := range f.Edits {
			keep[e.Asset] = true
			e.Repository = repository
			newer, err := outdates(tx, e, f.Asked)
			if err != nil {
				return done, err
			}
			if !newer {
				continue
			}
			if err := write(tx, e, true); err != nil {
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
			if err := dropStudioEdit(tx, dropStudioEditParams{AssetID: r.AssetID, Asked: micros(f.Asked)}); err != nil {
				return done, fmt.Errorf("take the Studio edit of %s from the list: %w", a, err)
			}
		}
		return done, nil
	}
}

// outdates reports whether the row of an edit's Asset is to say what its record,
// read since the instant asked, does. A row written since then is newer than the
// read, and a later edit in another Repository stays.
func outdates(q db.Query, e sidecar.StudioEdit, asked time.Time) (bool, error) {
	r, err := studioEditOf(q, studioEditOfParams{AssetID: e.Asset.String()})
	if noRows(err) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the Studio edit of %s: %w", e.Asset, err)
	}
	at := micros(e.EditedAt)
	switch {
	case !instant(r.WrittenAt).Before(instant(micros(asked))):
		return false, nil
	case r.Edited == 0:
		return true, nil
	case r.RepositoryID == e.Repository.String():
		return !instant(r.EditedAt).Equal(instant(at)), nil
	}
	return instant(r.EditedAt).Before(instant(at)), nil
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
