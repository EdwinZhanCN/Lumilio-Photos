package store

import (
	"encoding/json"
	"fmt"

	albumstore "lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

var albums = albumstore.Albums{}

// bookkeeping is the scope in which a keeper is compared and taken back: a
// merge copies every membership of a duplicate, also in another user's album,
// and the group's own scope has admitted the caller.
var bookkeeping = owner.System()

// keeperFacts reads everything of the keeper a that a merge can change.
func keeperFacts(q db.Query, a assetstore.Asset) (duplicate.KeeperFacts, error) {
	out := duplicate.KeeperFacts{Holder: duplicate.Holder{Rating: a.Rating, Liked: a.Liked, Description: duplicate.DescriptionOf(a.SpecificMetadata)}}
	in, err := albums.OfAsset(bookkeeping, a.ID)(q)
	if err != nil {
		return out, fmt.Errorf("read the keeper's albums: %w", err)
	}
	for _, m := range in {
		out.Albums = append(out.Albums, duplicate.AlbumLink{Album: int64(m.ID), Added: m.AddedTime.UnixMicro()})
	}
	on, err := tags.ForAsset(q, a.ID)
	if err != nil {
		return out, fmt.Errorf("read the keeper's tags: %w", err)
	}
	for _, t := range on {
		out.Tags = append(out.Tags, duplicate.TagLink{Tag: t.Tag.ID, Confidence: t.Confidence, Source: t.Source})
	}
	return out, nil
}

// changesSince is what the transaction changed of the keeper, as the group
// keeps it.
func changesSince(tx db.Tx, keeper id.ID, before duplicate.KeeperFacts) (string, error) {
	a, err := assets.ByID(tx, keeper)
	if err != nil {
		return "", fmt.Errorf("load the merged keeper: %w", err)
	}
	after, err := keeperFacts(tx, a)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(duplicate.ChangesOf(before, after))
	return string(out), err
}

// UndoFacts reads what an undo decides on. Whether the trash is registered is
// the caller's fact; Trash is false here.
func (Groups) UndoFacts(sc owner.Scope, gid id.ID) db.Read[duplicate.UndoFacts] {
	return func(q db.Query) (duplicate.UndoFacts, error) {
		g, ok, err := loadGroup(q, sc, gid)
		if err != nil || !ok {
			return duplicate.UndoFacts{}, err
		}
		members, err := loadMembers(q, gid)
		return duplicate.UndoFacts{Visible: true, Group: g, Members: members}, err
	}
}

// Undo is the write of an undo, after the members in the trash were restored:
// in one transaction the group is read and decided again, the keeper loses what
// the merge gave it and the user has not changed since, and the group takes the
// state the decision chose, its roles as the detection gave them.
func (Groups) Undo(sc owner.Scope, gid id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		done := struct{}{}
		facts, err := Groups{}.UndoFacts(sc, gid)(tx)
		if err != nil {
			return done, err
		}
		to, err := duplicate.DecideUndoWrite(facts)
		if err != nil {
			return done, err
		}
		if err := takeBack(tx, facts.Group); err != nil {
			return done, err
		}
		if err := resetRoles(tx, resetRolesParams{GroupID: gid.String()}); err != nil {
			return done, fmt.Errorf("reset the roles of an undone group: %w", err)
		}
		n, err := markUndone(tx, markUndoneParams{Status: string(to), UpdatedAt: db.TimeOf(tx.Now()), GroupID: gid.String()})
		if err != nil {
			return done, fmt.Errorf("mark group undone: %w", err)
		}
		if n != 1 {
			return done, fmt.Errorf("mark group undone: %d rows for the merged group %s", n, gid)
		}
		return done, nil
	}
}

// takeBack takes from the keeper of a merged group what the merge gave it.
func takeBack(tx db.Tx, g duplicate.Group) error {
	row, err := mergeChanges(tx, mergeChangesParams{GroupID: g.ID.String()})
	if err != nil {
		return fmt.Errorf("read what the merge changed: %w", err)
	}
	var changes duplicate.Changes
	if err := json.Unmarshal([]byte(row.MergeChanges), &changes); err != nil {
		return fmt.Errorf("decode what the merge changed: %w", err)
	}
	keeper, err := assets.ByID(tx, g.Keeper)
	if err != nil {
		return fmt.Errorf("load the keeper: %w", err)
	}
	now, err := keeperFacts(tx, keeper)
	if err != nil {
		return err
	}
	left := changes.Since(now)
	in, err := albums.OfAsset(bookkeeping, g.Keeper)(tx)
	if err != nil {
		return fmt.Errorf("read the keeper's albums: %w", err)
	}
	for _, m := range in {
		for _, a := range left.Albums {
			if int64(m.ID) != a.Album {
				continue
			}
			if _, err := albums.Remove(bookkeeping, m.Album, g.Keeper)(tx); err != nil {
				return err
			}
		}
	}
	for _, t := range left.Tags {
		if t.Was == nil {
			err = tags.Remove(tx, g.Keeper, t.Now.Tag)
		} else {
			err = tags.Add(tx, g.Keeper, t.Was.Tag, t.Was.Confidence, t.Was.Source)
		}
		if err != nil {
			return err
		}
	}
	if left.Rating != nil {
		if err := assets.SetRating(tx, g.Keeper, left.Rating.Was); err != nil {
			return err
		}
	}
	if left.Liked {
		if err := assets.SetLiked(tx, g.Keeper, false); err != nil {
			return err
		}
	}
	if left.Description != "" {
		specific, err := duplicate.WithoutDescription(keeper.SpecificMetadata)
		if err != nil {
			return err
		}
		if err := assets.SetSpecificMetadata(tx, g.Keeper, []byte(specific)); err != nil {
			return err
		}
	}
	return nil
}
